package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Lidarr de mentira no formato da API 3.1 (v1), com artistas e discos inventados.
func fakeLidarr(t *testing.T, f *fake) string {
	day := func(d int) string {
		return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, d).Format(time.RFC3339)
	}
	ago := func(d float64) string {
		return time.Now().Add(-time.Duration(d * 24 * float64(time.Hour))).UTC().Format(time.RFC3339)
	}
	album := func(id int, title, group, edition, artist string, files, tracks int, release string, cover bool) obj {
		img := []obj{{"coverType": "disc"}}
		if cover {
			img = append(img, obj{"coverType": "cover"})
		}
		return obj{"id": id, "title": title, "foreignAlbumId": group, "releaseDate": release, "monitored": true, "images": img,
			"artist": obj{"artistName": artist}, "statistics": obj{"trackFileCount": files, "trackCount": tracks},
			"releases": []obj{{"foreignReleaseId": edition}}}
	}
	albums := map[string]obj{
		"1": album(1, "Mesmo Nome", "G-1", "e-1", "Banda Um", 10, 10, "2020-05-01T00:00:00Z", true),
		"2": album(2, "Mesmo Nome", "g-2", "e-2", "Banda Dois", 8, 10, "2021-05-01T00:00:00Z", true), // incompleto e fora do Jellyfin
		"3": album(3, "Sem Capa", "g-3", "e-3", "Banda Um", 5, 5, "2019-05-01T00:00:00Z", false),     // só a edição bate
		"4": album(4, "Apagado", "g-4", "e-4", "Banda Um", 0, 9, "2018-05-01T00:00:00Z", true),
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.log(r)
		if f.down["lidarr"] {
			w.WriteHeader(503)
			return
		}
		if r.Header.Get("X-Api-Key") != arrKey {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v1/history/since":
			h := func(id int, d float64) obj { return obj{"albumId": id, "date": ago(d)} }
			if q.Get("eventType") != "trackFileImported" {
				w.WriteHeader(400)
				return
			}
			reply(w, []obj{h(1, 3), h(1, 3.1), h(2, 1), h(3, 5), h(4, 2)})
		case "/api/v1/album":
			if len(q["albumIds"]) == 0 {
				t.Error("pediu a coleção inteira ao Lidarr")
			}
			out := []obj{}
			for _, id := range q["albumIds"] {
				if x, ok := albums[id]; ok {
					out = append(out, x)
				}
			}
			reply(w, out)
		case "/api/v1/queue":
			x := album(5, "A Caminho", "g-5", "e-5", "", 0, 7, day(-3), true)
			delete(x, "artist")
			rec := obj{"albumId": 5, "album": x, "artist": obj{"artistName": "Vários"}, "size": 100, "sizeleft": 40, "status": "downloading", "timeleft": "00:05:00"}
			reply(w, obj{"totalRecords": 3, "records": []obj{rec, rec, // o mesmo disco em dois downloads
				{"album": album(6, "Travado", "g-6", "e-6", "Banda Um", 0, 7, day(-3), true), "status": "completed", "trackedDownloadState": "importFailed"}}})
		case "/api/v1/wanted/missing":
			reply(w, obj{"totalRecords": 77, "records": []obj{album(7, "Faltando", "g-7", "e-7", "Banda Um", 0, 9, "2017-01-01T00:00:00Z", true),
				{"id": 8, "title": "Sem Data", "foreignAlbumId": "g-8", "statistics": obj{}}}})
		case "/api/v1/calendar":
			reply(w, []obj{album(10, "Depois", "g-10", "e-10", "Banda Um", 0, 9, day(9), true), album(9, "Amanhã", "g-9", "e-9", "Banda Um", 0, 9, day(1), true),
				album(11, "Hoje", "g-11", "e-11", "Banda Um", 0, 9, day(0), true), album(12, "Vazou", "g-12", "e-12", "Banda Um", 9, 9, day(2), true)})
		case "/api/v1/mediacover/album/1/cover-500.jpg", "/api/v1/mediacover/album/2/cover-500.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("jpg"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func musicEnv(t *testing.T, f *fake) map[string]string {
	jf := swap(t, f.jf.URL, func(w http.ResponseWriter, r *http.Request) bool {
		if f.down["jellyfin"] || r.URL.Query().Get("includeItemTypes") != "MusicAlbum" {
			return false
		}
		return reply(w, obj{"Items": []obj{
			{"Id": hid(901), "Name": "Mesmo Nome", "Type": "MusicAlbum", "ProviderIds": obj{"MusicBrainzReleaseGroup": "g-1", "MusicBrainzAlbum": "outra-edicao"}},
			{"Id": hid(903), "Name": "Sem Capa", "Type": "MusicAlbum", "ProviderIds": obj{"MusicBrainzAlbum": "E-3"}},
			{"Id": hid(904), "Name": "Mesmo Nome", "Type": "MusicAlbum", "ProviderIds": obj{"MusicBrainzReleaseGroup": "g-99", "MusicBrainzAlbum": "e-2"}}, // o grupo manda
			{"Id": hid(905), "Name": "Mesmo Nome", "Type": "MusicAlbum"}}})
	})
	return map[string]string{"JELLYFIN_URL": jf, "LIDARR_URL": fakeLidarr(t, f), "LIDARR_PUBLIC_URL": "https://lidarr.example", "LIDARR_API_KEY": arrKey}
}

func TestLidarrView(t *testing.T) {
	f := newFake(t)
	c := f.start(t, musicEnv(t, f))
	c.login()
	v := get[ArrView](c, "/api/lidarr")
	got := []string{}
	for _, x := range v.Arrived.Items {
		got = append(got, fmt.Sprintf("%s|%s|%d/%d|%s|%s|%v", x.Title, x.Name, x.Have, x.Tracks, x.Seen, x.OpensIn, x.Poster != ""))
		if x.ID != "" || x.Kind != "album" {
			t.Fatalf("disco com botão de visto: %+v", x)
		}
	}
	want := "Mesmo Nome|Banda Dois|8/10|absent|lidarr|true;Mesmo Nome|Banda Um|10/10||jellyfin|true;Sem Capa|Banda Um|5/5||jellyfin|false"
	if strings.Join(got, ";") != want || v.Arrived.Total != 3 {
		t.Fatalf("obtido  %v\nesperado %s", got, want)
	}
	if v.Arrived.Items[0].Link != "https://lidarr.example/album/g-2" || !strings.HasSuffix(v.Arrived.Items[1].Link, hid(901)) {
		t.Fatalf("links: %s %s", v.Arrived.Items[0].Link, v.Arrived.Items[1].Link)
	}
	d := v.Downloading.Items
	if len(d) != 2 || d[0].Name != "Vários" || d[0].Progress != 60 || d[1].Status != "blocked" {
		t.Fatalf("baixando: %+v", d)
	}
	if v.Missing.Total != 77 || v.Missing.Items[1].Date != nil || v.Missing.Items[1].Year != 0 {
		t.Fatalf("faltantes: %+v", v.Missing)
	}
	u := v.Upcoming.Items
	if len(u) != 2 || u[0].Title != "Amanhã" || u[0].Date.UTC().Hour() != 12 {
		t.Fatalf("lançamentos: %+v", u)
	}
}

func TestLidarrLimitedPerson(t *testing.T) {
	f := newFake(t)
	f.admin = false
	c := f.start(t, musicEnv(t, f))
	c.login()
	v := get[ArrView](c, "/api/lidarr")
	if !v.Limited || v.Arrived.Total != 2 || v.Missing != nil || v.Downloading != nil || v.Upcoming != nil {
		t.Fatalf("viu discos fora das bibliotecas dela: %+v", v)
	}
	for p, want := range map[string]int{"/img/lidarr/1": 200, "/img/lidarr/2": 404, "/img/lidarr/999": 404, "/img/lidarr/x": 404} {
		if code, _, _ := c.do("GET", p, nil); code != want {
			t.Fatalf("%s: %d, esperado %d", p, code, want)
		}
	}
}

func TestLidarrAndJellyfinDown(t *testing.T) {
	for _, admin := range []bool{true, false} {
		f := newFake(t)
		f.admin = admin
		c := f.start(t, musicEnv(t, f))
		c.login()
		f.down["jellyfin"] = true
		v := get[ArrView](c, "/api/lidarr")
		if !v.JellyfinDown || admin != (v.Arrived != nil) || (admin && v.Arrived.Items[0].OpensIn != "lidarr") {
			t.Fatalf("admin=%v: %+v", admin, v)
		}
		f.down["jellyfin"], f.down["lidarr"] = false, true
		c.app.cache.m = map[string]*entry{}
		if code, body, _ := c.do("GET", "/api/lidarr", nil); code != 502 || !strings.Contains(body, `"status"`) {
			t.Fatalf("lidarr fora: %d %s", code, body)
		}
		get[ArrView](c, "/api/sonarr")
		get[ArrView](c, "/api/radarr")
	}
}

func TestLidarrIsOptionalAndReadOnly(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	c.login()
	if code, body, _ := c.do("GET", "/api/lidarr", nil); code != 404 || !strings.Contains(body, "disabled") {
		t.Fatal(code, body)
	}
	if code, _, _ := c.do("GET", "/img/lidarr/1", nil); code != 404 {
		t.Fatal(code)
	}
	if v := get[obj](c, "/api/config"); v["lidarr"] != false || v["problems"] != nil {
		t.Fatalf("%v", v)
	}
	c = f.start(t, musicEnv(t, f))
	f.calls = nil
	for _, m := range []string{"POST", "PUT", "DELETE"} {
		if _, err := c.app.lidarr.do(t.Context(), m, "/api/v1/album", nil, nil, ""); err != errForbidden {
			t.Fatalf("%s saiu para o Lidarr", m)
		}
	}
	for _, p := range []string{"/api/v1/command", "/api/v1/config/host", "/api/v1/album/1", "/api/v3/series", "/api/v1/mediacover/album/1/../../host"} {
		if _, err := c.app.lidarr.do(t.Context(), "GET", p, nil, nil, ""); err != errForbidden {
			t.Fatalf("%q saiu para o Lidarr", p)
		}
	}
	if _, err := c.app.sonarr.do(t.Context(), "GET", "/api/v1/album", nil, nil, ""); err != errForbidden || len(f.calls) != 0 {
		t.Fatalf("lista do Lidarr valeu no Sonarr: %v %v", err, f.calls)
	}
}
