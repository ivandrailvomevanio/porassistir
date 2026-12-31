package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Respostas no formato das APIs reais (Jellyfin 12.4, Sonarr 4, Radarr 7), com
// títulos, pessoas e chaves inventados.
const (
	arrKey   = "chave-de-teste-arr"
	userTok  = "token-de-teste"
	adminID  = "0000000000000000000000000000000a"
	personID = "0000000000000000000000000000000b"
)

func hid(n int) string { return fmt.Sprintf("%032x", n) }

type fake struct {
	mu       sync.Mutex
	admin    bool
	down     map[string]bool
	revoked  bool
	calls    []string
	jf, s, r *httptest.Server
}

func (f *fake) log(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
}

type obj = map[string]any

func newFake(t testing.TB) *fake {
	f := &fake{admin: true, down: map[string]bool{}}
	ago := func(d float64) string {
		return time.Now().Add(-time.Duration(d * 24 * float64(time.Hour))).UTC().Format(time.RFC3339)
	}
	send := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	ud := func(played bool, pct float64, un int) obj {
		return obj{"Played": played, "PlayedPercentage": pct, "UnplayedItemCount": un}
	}
	series := []obj{
		{"Id": hid(101), "Name": "Farol de Inverno", "Type": "Series", "ProductionYear": 2025, "ProviderIds": obj{"Tvdb": "9001"}, "ImageTags": obj{"Primary": "a"}, "UserData": ud(false, 0, 3)},
		{"Id": hid(102), "Name": "A Oficina das Marés", "Type": "Series", "ProductionYear": 2023, "ProviderIds": obj{"Imdb": "tt9002"}, "ImageTags": obj{"Primary": "a"}, "UserData": ud(false, 0, 12)},
		{"Id": hid(103), "Name": "Série Toda Vista", "Type": "Series", "ProviderIds": obj{"Tvdb": "9003"}, "UserData": ud(true, 0, 0)},
	}
	ep := func(id, s, e, tvdb int, played bool, created float64) obj {
		return obj{"Id": hid(id), "Name": fmt.Sprintf("Episódio %d", e), "Type": "Episode", "SeriesId": hid(101), "SeriesName": "Farol de Inverno",
			"ParentIndexNumber": s, "IndexNumber": e, "ProviderIds": obj{"Tvdb": fmt.Sprint(tvdb)}, "DateCreated": ago(created),
			"SeriesPrimaryImageTag": "a", "RunTimeTicks": 1000, "UserData": ud(played, 0, 0)}
	}
	eps := []obj{ep(201, 1, 1, 501, true, 9), ep(202, 1, 2, 502, false, 1.2), ep(203, 1, 3, 0, false, 0.1)}
	movie := func(id int, name string, tmdb string, played bool, created float64) obj {
		return obj{"Id": hid(id), "Name": name, "Type": "Movie", "ProductionYear": 2024, "ProviderIds": obj{"Tmdb": tmdb}, "DateCreated": ago(created), "ImageTags": obj{"Primary": "a"}, "UserData": ud(played, 0, 0)}
	}
	movies := []obj{movie(301, "O Último Bonde", "7001", false, 2), movie(302, "Sal na Estrada", "7002", true, 3), movie(303, "Mapa de Vidro", "7003", false, 200)}
	list := func(v []obj) obj { return obj{"Items": v, "TotalRecordCount": len(v)} }

	f.jf = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.log(r)
		if f.down["jellyfin"] {
			w.WriteHeader(503)
			return
		}
		auth, p := r.Header.Get("Authorization"), r.URL.Path
		uid := personID
		if f.admin {
			uid = adminID
		}
		user := obj{"Id": uid, "Name": "Pessoa Teste", "Policy": obj{"IsAdministrator": f.admin}}
		switch {
		case p == "/QuickConnect/Enabled":
			send(w, true)
			return
		case p == "/QuickConnect/Initiate":
			send(w, obj{"Secret": "segredo-qc", "Code": "123456"})
			return
		case p == "/QuickConnect/Connect":
			send(w, obj{"Authenticated": r.URL.Query().Get("secret") == "segredo-qc"})
			return
		case p == "/Users/AuthenticateWithQuickConnect":
			send(w, obj{"AccessToken": userTok, "User": user})
			return
		case p == "/Users/AuthenticateByName":
			var in struct{ Username, Pw string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Pw != "certa" {
				w.WriteHeader(401)
				return
			}
			send(w, obj{"AccessToken": userTok, "User": user})
			return
		}
		if f.revoked || !strings.Contains(auth, `Token="`+userTok+`"`) {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		switch {
		case p == "/Users/Me":
			send(w, user)
		case p == "/Sessions":
			send(w, []obj{
				{"UserId": uid, "UserName": "Pessoa Teste", "DeviceName": "Sala", "NowPlayingItem": eps[1], "PlayState": obj{"PositionTicks": 400}},
				{"UserId": hid(12), "UserName": "Outra Pessoa", "DeviceName": "Quarto", "NowPlayingItem": movies[0], "PlayState": obj{"PositionTicks": 1}},
				{"UserId": hid(13), "UserName": "Parada"}})
		case p == "/UserItems/Resume":
			e := ep(202, 1, 2, 502, false, 1.2)
			e["UserData"] = ud(false, 40, 0)
			send(w, list([]obj{e}))
		case p == "/Shows/NextUp":
			send(w, list([]obj{eps[2]}))
		case strings.HasSuffix(p, "/Episodes"):
			send(w, list(eps))
		case p == "/Items" && q.Get("includeItemTypes") == "Series":
			send(w, list(series))
		case p == "/Items" && q.Get("includeItemTypes") == "Movie":
			send(w, list(movies))
		case p == "/Items" && q.Get("includeItemTypes") == "Episode":
			send(w, obj{"Items": []obj{eps[2], eps[1]}, "TotalRecordCount": 15})
		case strings.Contains(p, "/Images/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png"))
		default:
			w.WriteHeader(404)
		}
	}))

	arr := func(name string, h func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.log(r)
			if f.down[name] {
				w.WriteHeader(503)
				return
			}
			if r.Header.Get("X-Api-Key") != arrKey {
				w.WriteHeader(401)
				return
			}
			h(w, r)
		}))
	}
	se := func(id, sid, s, e, tvdb int, file bool, air string) obj {
		return obj{"id": id, "seriesId": sid, "tvdbId": tvdb, "seasonNumber": s, "episodeNumber": e, "title": fmt.Sprintf("Episódio %d", e), "airDateUtc": air, "hasFile": file}
	}
	f.s = arr("sonarr", func(w http.ResponseWriter, r *http.Request) {
		hist := func(sid int, e obj, d float64) obj {
			return obj{"seriesId": sid, "episodeId": e["id"], "date": ago(d), "episode": e}
		}
		switch r.URL.Path {
		case "/api/v3/series":
			send(w, []obj{{"id": 1, "title": "Farol de Inverno", "titleSlug": "farol", "tvdbId": 9001},
				{"id": 2, "title": "Título Diferente", "titleSlug": "oficina", "tvdbId": 1, "imdbId": "tt9002"},
				{"id": 3, "title": "Recém-chegada", "titleSlug": "recem", "tvdbId": 9009}})
		case "/api/v3/history/since":
			send(w, []obj{
				hist(1, se(11, 1, 1, 1, 501, true, ago(10)), 9),
				hist(1, se(12, 1, 1, 2, 502, true, ago(2)), 1.2),
				hist(1, se(12, 1, 1, 2, 502, true, ago(2)), 0.5),  // troca por versão melhor
				hist(1, se(13, 1, 1, 3, 503, true, ago(1)), 0.1),  // sem ID de episódio no Jellyfin
				hist(3, se(31, 3, 1, 1, 601, true, ago(1)), 0.2),  // série ausente no Jellyfin
				hist(3, se(32, 3, 1, 2, 602, false, ago(1)), 0.2), // arquivo já apagado
			})
		case "/api/v3/queue":
			send(w, obj{"totalRecords": 3, "records": []obj{
				{"seriesId": 2, "episodeId": 21, "episode": se(21, 2, 2, 1, 0, false, ago(1)), "size": 100, "sizeleft": 25, "timeleft": "00:12:00", "status": "downloading", "trackedDownloadState": "downloading", "trackedDownloadStatus": "ok", "downloadId": "x"},
				{"seriesId": 2, "episodeId": 22, "episode": se(22, 2, 2, 2, 0, false, ago(1)), "size": 100, "sizeleft": 25, "status": "downloading", "trackedDownloadState": "downloading", "trackedDownloadStatus": "ok", "downloadId": "x"},
				{"seriesId": 3, "episodeId": 33, "episode": se(33, 3, 1, 3, 0, false, ago(1)), "size": 100, "sizeleft": 0, "status": "completed", "trackedDownloadState": "importBlocked", "trackedDownloadStatus": "warning", "downloadId": "y"}}})
		case "/api/v3/wanted/missing":
			send(w, obj{"totalRecords": 44, "records": []obj{se(41, 2, 1, 4, 0, false, ago(30)), se(42, 2, 1, 5, 0, false, ago(23))}})
		case "/api/v3/calendar":
			send(w, []obj{se(51, 1, 1, 4, 0, false, ago(-2)), se(52, 2, 2, 3, 0, false, ago(-5))})
		default:
			w.WriteHeader(404)
		}
	})
	f.r = arr("radarr", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/movie":
			send(w, []obj{
				{"id": 1, "title": "O Último Bonde", "year": 2024, "tmdbId": 7001, "hasFile": true, "monitored": true, "movieFile": obj{"dateAdded": ago(2)}},
				{"id": 2, "title": "Sal na Estrada", "year": 2024, "tmdbId": 7002, "hasFile": true, "monitored": true, "movieFile": obj{"dateAdded": ago(3)}},
				{"id": 3, "title": "Ainda Não Lido", "year": 2025, "tmdbId": 7009, "hasFile": true, "monitored": true, "movieFile": obj{"dateAdded": ago(1)}},
				{"id": 4, "title": "Por Lançar", "year": 2027, "tmdbId": 7010, "monitored": true},
				{"id": 5, "title": "Não Monitorado", "year": 2020, "tmdbId": 7011}})
		case "/api/v3/queue":
			send(w, obj{"totalRecords": 0, "records": []obj{}})
		case "/api/v3/mediacover/1/poster-500.jpg":
			w.Header().Set("Content-Type", "text/html") // origem com resposta errada
			_, _ = w.Write([]byte("<script>"))
		default:
			w.WriteHeader(404)
		}
	})
	t.Cleanup(func() { f.jf.Close(); f.s.Close(); f.r.Close() })
	return f
}

func (f *fake) start(t testing.TB, env map[string]string) *client {
	base := map[string]string{"JELLYFIN_URL": f.jf.URL, "JELLYFIN_PUBLIC_URL": "https://jf.example", "SONARR_URL": f.s.URL, "SONARR_PUBLIC_URL": "https://sonarr.example",
		"SONARR_API_KEY": arrKey, "RADARR_URL": f.r.URL, "RADARR_PUBLIC_URL": "https://radarr.example", "RADARR_API_KEY": arrKey, "SESSION_SECRET": strings.Repeat("s", 40)}
	for k, v := range env {
		base[k] = v
	}
	for k, v := range base {
		t.(*testing.T).Setenv(k, v)
	}
	a, err := newApp(loadConfig())
	if err != nil {
		t.Fatal(err)
	}
	return &client{t: t, h: a.routes(), app: a, jar: map[string]*http.Cookie{}}
}

type client struct {
	t   testing.TB
	h   http.Handler
	app *app
	jar map[string]*http.Cookie
}

func (c *client) do(method, path string, body any, hdr ...string) (int, string, *http.Response) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, path, rd)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	for _, k := range c.jar {
		r.AddCookie(k)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	for _, k := range w.Result().Cookies() {
		if k.MaxAge < 0 {
			delete(c.jar, k.Name)
		} else {
			c.jar[k.Name] = k
		}
	}
	return w.Code, w.Body.String(), w.Result()
}

func (c *client) login() {
	c.t.Helper()
	if code, body, _ := c.do("POST", "/api/login", obj{"username": "p", "password": "certa"}); code != 200 {
		c.t.Fatalf("login: %d %s", code, body)
	}
}

func get[T any](c *client, path string) T {
	c.t.Helper()
	code, body, _ := c.do("GET", path, nil)
	if code != 200 {
		c.t.Fatalf("%s: %d %s", path, code, body)
	}
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		c.t.Fatal(err)
	}
	if strings.Contains(body, arrKey) || strings.Contains(body, userTok) {
		c.t.Fatalf("%s expôs um segredo", path)
	}
	return v
}

func TestJellyfinView(t *testing.T) {
	c := newFake(t).start(t, nil)
	c.login()
	v := get[JellyfinView](c, "/api/jellyfin")
	if *v.UnseenEpisodes != 15 || *v.UnseenMovies != 2 {
		t.Fatalf("contagem: %d episódios, %d filmes", *v.UnseenEpisodes, *v.UnseenMovies)
	}
	if len(v.Series.Items) != 2 || v.Series.Items[0].Title != "Farol de Inverno" || len(v.Series.Items[0].New) != 2 {
		t.Fatalf("séries: %+v", v.Series.Items)
	}
	if len(v.Playing.Items) != 2 || v.Playing.Items[0].Progress != 40 {
		t.Fatalf("assistindo agora: %+v", v.Playing.Items)
	}
	if v.Movies.Items[0].Link != "https://jf.example/web/#/details?id="+hid(301) {
		t.Fatalf("link: %s", v.Movies.Items[0].Link)
	}
}

func TestSonarrArrivedCrossesByID(t *testing.T) {
	c := newFake(t).start(t, nil)
	c.login()
	v := get[ArrView](c, "/api/sonarr")
	got := map[string]string{}
	for _, x := range v.Arrived.Items {
		got[fmt.Sprintf("%s %d", x.Title, x.Episode)] = x.Seen + " " + x.OpensIn
	}
	want := map[string]string{"Farol de Inverno 2": "no jellyfin", "Farol de Inverno 3": "no jellyfin", "Recém-chegada 1": "absent sonarr"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("obtido %v, esperado %v", got, want)
	}
	if len(v.Downloading.Items) != 2 || v.Downloading.Items[0].Count != 2 || v.Downloading.Items[0].Progress != 75 || v.Downloading.Items[1].Status != "blocked" {
		t.Fatalf("baixando: %+v", v.Downloading.Items)
	}
	if v.Missing.Total != 44 || len(v.Upcoming.Items) != 2 {
		t.Fatalf("faltantes %d, próximos %d", v.Missing.Total, len(v.Upcoming.Items))
	}
}

func TestRadarrView(t *testing.T) {
	c := newFake(t).start(t, nil)
	c.login()
	v := get[ArrView](c, "/api/radarr")
	if len(v.Arrived.Items) != 2 || v.Arrived.Items[0].Seen != "absent" || v.Arrived.Items[1].Seen != "no" {
		t.Fatalf("chegaram: %+v", v.Arrived.Items)
	}
	if len(v.Missing.Items) != 1 || v.Missing.Items[0].Title != "Por Lançar" {
		t.Fatalf("faltantes: %+v", v.Missing.Items)
	}
}

func TestPersonWithoutAdminSeesOnlyTheirOwn(t *testing.T) {
	f := newFake(t)
	f.admin = false
	c := f.start(t, nil)
	c.login()
	if v := get[JellyfinView](c, "/api/jellyfin"); len(v.Playing.Items) != 1 || v.Playing.Items[0].Who != "" {
		t.Fatalf("viu a sessão de outra pessoa: %+v", v.Playing.Items)
	}
	v := get[ArrView](c, "/api/sonarr")
	if !v.Limited || v.Missing != nil || v.Downloading != nil || v.Upcoming != nil || len(v.Arrived.Items) != 2 {
		t.Fatalf("viu títulos fora das bibliotecas dela: %+v", v)
	}
	if r := get[ArrView](c, "/api/radarr"); len(r.Arrived.Items) != 1 || r.Missing != nil {
		t.Fatalf("radarr: %+v", r)
	}
}

func TestOneSourceDownDoesNotAffectOthers(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	c.login()
	f.down["radarr"] = true
	if code, body, _ := c.do("GET", "/api/radarr", nil); code != 502 || !strings.Contains(body, `"status"`) {
		t.Fatalf("radarr fora: %d %s", code, body)
	}
	get[ArrView](c, "/api/sonarr")
	get[JellyfinView](c, "/api/jellyfin")
}

func TestJellyfinDownMeansUnknownNotUnseen(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	c.login()
	get[obj](c, "/api/me") // quem é a pessoa fica em cache curto
	f.down["jellyfin"] = true
	v := get[ArrView](c, "/api/sonarr")
	if !v.JellyfinDown || len(v.Arrived.Items) == 0 {
		t.Fatalf("%+v", v)
	}
	for _, x := range v.Arrived.Items {
		if x.Seen != "unknown" {
			t.Fatalf("afirmou %q sem o Jellyfin", x.Seen)
		}
	}
}

func TestSessionCookieAndRevocation(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	if code, _, _ := c.do("GET", "/api/sonarr", nil); code != 401 {
		t.Fatal("respondeu sem login")
	}
	_, _, resp := c.do("POST", "/api/login", obj{"username": "p", "password": "certa"})
	k := resp.Cookies()[0]
	if !k.HttpOnly || !k.Secure || k.SameSite != http.SameSiteStrictMode || strings.Contains(k.Value, userTok) {
		t.Fatalf("cookie: %+v", k)
	}
	f.revoked = true
	if code, _, _ := c.do("GET", "/api/me", nil); code != 401 || len(c.jar) != 0 {
		t.Fatalf("token revogado continuou valendo: %d", code)
	}
}

func TestForgedCookieIsRejected(t *testing.T) {
	c := newFake(t).start(t, nil)
	c.do("POST", "/api/quickconnect", obj{})
	c.jar[sessionCookie] = &http.Cookie{Name: sessionCookie, Value: c.jar[quickCookie].Value}
	if code, _, _ := c.do("GET", "/api/me", nil); code != 401 {
		t.Fatal("cookie de Quick Connect aceito como sessão")
	}
}

func TestQuickConnect(t *testing.T) {
	c := newFake(t).start(t, nil)
	if _, body, _ := c.do("POST", "/api/quickconnect", obj{}); !strings.Contains(body, "123456") || strings.Contains(body, "segredo-qc") {
		t.Fatal(body)
	}
	if code, body, _ := c.do("POST", "/api/quickconnect/check", obj{}); code != 200 {
		t.Fatal(code, body)
	}
	get[obj](c, "/api/me")
}

func TestLoginLimit(t *testing.T) {
	c := newFake(t).start(t, nil)
	for range 5 {
		if code, _, _ := c.do("POST", "/api/login", obj{"username": "p", "password": "errada"}); code != 403 {
			t.Fatal(code)
		}
	}
	if code, _, _ := c.do("POST", "/api/login", obj{"username": "p", "password": "certa"}); code != 429 {
		t.Fatalf("não limitou: %d", code)
	}
}

func TestCrossSitePostIsRefused(t *testing.T) {
	c := newFake(t).start(t, nil)
	if code, _, _ := c.do("POST", "/api/quickconnect", obj{}, "Sec-Fetch-Site", "cross-site"); code != 403 {
		t.Fatal(code)
	}
	if code, _, _ := c.do("POST", "/api/quickconnect", nil); code != 403 {
		t.Fatal(code)
	}
}

func TestOnlyAllowedCallsLeaveTheServer(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	ctx := t.Context()
	for _, m := range []string{"POST", "PUT", "DELETE"} {
		if _, err := c.app.sonarr.do(ctx, m, "/api/v3/series", nil, nil, ""); err != errForbidden {
			t.Fatalf("%s saiu para o Sonarr", m)
		}
	}
	for _, p := range []string{"/api/v3/command", "/api/v3/config/host", "/api/v3/series/1", "/api/v3/mediacover/../config/host", "/api/v3/series\n"} {
		if _, err := c.app.radarr.do(ctx, "GET", p, nil, nil, ""); err != errForbidden {
			t.Fatalf("%q saiu para o Radarr", p)
		}
	}
	if _, err := c.app.jellyfin.do(ctx, "POST", "/Items/"+hid(1)+"/Images/Primary", nil, nil, ""); err != errForbidden {
		t.Fatal("escrita saiu para o Jellyfin")
	}
	if len(f.calls) != 0 {
		t.Fatalf("chamadas indevidas: %v", f.calls)
	}
}

func TestImages(t *testing.T) {
	c := newFake(t).start(t, nil)
	if code, _, _ := c.do("GET", "/img/jellyfin/"+hid(101), nil); code != 401 {
		t.Fatal("imagem sem login")
	}
	c.login()
	if code, _, _ := c.do("GET", "/img/jellyfin/"+hid(101), nil); code != 200 {
		t.Fatal(code)
	}
	for _, p := range []string{"/img/radarr/1", "/img/radarr/..%2f1", "/img/outra/1", "/img/jellyfin/xyz", "/img/sonarr/http:%2f%2fmal.example"} {
		if code, _, _ := c.do("GET", p, nil); code != 404 {
			t.Fatalf("%s: %d", p, code)
		}
	}
}

func TestSecretFileIsReread(t *testing.T) {
	file := filepath.Join(t.TempDir(), "k")
	_ = os.WriteFile(file, []byte("velha\n"), 0o600)
	f := newFake(t)
	c := f.start(t, map[string]string{"SONARR_API_KEY": "", "SONARR_API_KEY_FILE": file})
	c.login()
	if code, body, _ := c.do("GET", "/api/sonarr", nil); code != 502 || !strings.Contains(body, `"key"`) {
		t.Fatal(code, body)
	}
	_ = os.WriteFile(file, []byte(arrKey+"\n"), 0o600)
	get[ArrView](c, "/api/sonarr")
}

func TestWithoutConfiguration(t *testing.T) {
	t.Setenv("JELLYFIN_URL", "")
	a, err := newApp(loadConfig())
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: a.routes(), app: a, jar: map[string]*http.Cookie{}}
	if v := get[obj](c, "/api/config"); v["ready"] != false || !strings.Contains(fmt.Sprint(v["problems"]), "JELLYFIN_URL") {
		t.Fatalf("%v", v)
	}
}

func TestCacheJoinsCalls(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	c.login()
	for range 5 {
		get[ArrView](c, "/api/radarr")
	}
	n := 0
	for _, x := range f.calls {
		if x == "GET /api/v3/movie" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d chamadas ao Radarr", n)
	}
}

// TestDemo sobe a tela com os dados inventados: DEMO=127.0.0.1:8099 go test -run TestDemo
func TestDemo(t *testing.T) {
	addr := os.Getenv("DEMO")
	if addr == "" {
		t.Skip("defina DEMO=endereço:porta")
	}
	c := newFake(t).start(t, map[string]string{"COOKIE_SECURE": "false"})
	t.Fatal(http.ListenAndServe(addr, c.h))
}
