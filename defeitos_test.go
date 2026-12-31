package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Cada teste repete um defeito achado pela verificação independente da 0.1.0.

// swap põe na frente de uma origem falsa uma resposta própria para um caminho.
func swap(t *testing.T, target string, h func(w http.ResponseWriter, r *http.Request) bool) string {
	u, _ := url.Parse(target)
	px := httputil.NewSingleHostReverseProxy(u)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h(w, r) {
			px.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func reply(w http.ResponseWriter, v any) bool {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
	return true
}

func TestSeriesSplitAcrossLibraries(t *testing.T) {
	f := newFake(t)
	ep := func(id, n int, played bool) obj {
		return obj{"Id": hid(id), "Type": "Episode", "ParentIndexNumber": 1, "IndexNumber": n, "ProviderIds": obj{}, "UserData": obj{"Played": played}}
	}
	jf := swap(t, f.jf.URL, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/Items" && r.URL.Query().Get("includeItemTypes") == "Series":
			return reply(w, obj{"Items": []obj{
				{"Id": hid(101), "Type": "Series", "ProviderIds": obj{"Tvdb": "9001"}},
				{"Id": hid(111), "Type": "Series", "ProviderIds": obj{"Tvdb": "9001"}}}})
		case r.URL.Path == "/Shows/"+hid(101)+"/Episodes":
			return reply(w, obj{"Items": []obj{ep(1, 1, false), ep(2, 2, false)}})
		case r.URL.Path == "/Shows/"+hid(111)+"/Episodes": // o E2 tem cópia já vista
			return reply(w, obj{"Items": []obj{ep(3, 3, false), ep(4, 2, true)}})
		}
		return false
	})
	c := f.start(t, map[string]string{"JELLYFIN_URL": jf})
	c.login()
	got := map[int]string{}
	for _, x := range get[ArrView](c, "/api/sonarr").Arrived.Items {
		if x.Title == "Farol de Inverno" {
			got[x.Episode] = x.Seen
		}
	}
	if len(got) != 2 || got[1] != "no" || got[3] != "no" {
		t.Fatalf("%v", got)
	}
}

func TestJellyfinDownNeverLooksLikeAllSeen(t *testing.T) {
	for _, admin := range []bool{true, false} {
		f := newFake(t)
		f.admin = admin
		c := f.start(t, nil)
		c.login()
		f.down["jellyfin"] = true // sem nada em cache sobre a pessoa
		for _, p := range []string{"/api/sonarr", "/api/radarr"} {
			v := get[ArrView](c, p)
			if !v.JellyfinDown {
				t.Fatalf("%s não avisou", p)
			}
			if admin && (v.Arrived == nil || len(v.Arrived.Items) == 0 || v.Arrived.Items[0].Seen != "unknown") {
				t.Fatalf("%s administrador: %+v", p, v.Arrived)
			}
			if !admin && v.Arrived != nil {
				t.Fatalf("%s afirmou uma lista para quem é limitado: %+v", p, v.Arrived)
			}
		}
	}
}

func TestPosterOnlyOfOwnTitles(t *testing.T) {
	for _, admin := range []bool{true, false} {
		f := newFake(t)
		f.admin = admin
		img := func(target string) string {
			return swap(t, target, func(w http.ResponseWriter, r *http.Request) bool {
				if len(r.URL.Path) < 19 || r.URL.Path[:19] != "/api/v3/mediacover/" {
					return false
				}
				w.Header().Set("Content-Type", "image/jpeg")
				_, _ = w.Write([]byte("jpg"))
				return true
			})
		}
		c := f.start(t, map[string]string{"SONARR_URL": img(f.s.URL), "RADARR_URL": img(f.r.URL)})
		c.login()
		other := 404
		if admin {
			other = 200
		}
		for p, want := range map[string]int{"/img/sonarr/1": 200, "/img/sonarr/3": other, "/img/radarr/1": 200, "/img/radarr/3": other} {
			if code, _, _ := c.do("GET", p, nil); code != want {
				t.Fatalf("admin=%v %s: %d, esperado %d", admin, p, code, want)
			}
		}
	}
}

func TestQueueLongerThanOnePage(t *testing.T) {
	f := newFake(t)
	queue := func(target string, rec func(i int) obj) string {
		return swap(t, target, func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/api/v3/queue" {
				return false
			}
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
			rs := []obj{}
			for i := (page - 1) * size; i < min(page*size, 1210); i++ {
				rs = append(rs, rec(i))
			}
			return reply(w, obj{"totalRecords": 1210, "records": rs})
		})
	}
	sq := queue(f.s.URL, func(i int) obj { // 1210 episódios em 1206 downloads
		return obj{"id": i + 1, "seriesId": 1, "episodeId": i, "downloadId": strconv.Itoa(max(i, 4)), "status": "downloading"}
	})
	movies := []obj{}
	for i := range 1210 {
		movies = append(movies, obj{"id": i + 1, "title": "F", "tmdbId": i + 1})
	}
	rq := queue(f.r.URL, func(i int) obj { return obj{"id": i + 1, "movieId": i + 1, "status": "downloading"} })
	rq = swap(t, rq, func(w http.ResponseWriter, r *http.Request) bool {
		return r.URL.Path == "/api/v3/movie" && reply(w, movies)
	})
	c := f.start(t, map[string]string{"SONARR_URL": sq, "RADARR_URL": rq})
	c.login()
	if n := get[ArrView](c, "/api/sonarr").Downloading.Total; n != 1206 {
		t.Fatalf("sonarr: %d downloads", n)
	}
	if n := get[ArrView](c, "/api/radarr").Downloading.Total; n != 1210 {
		t.Fatalf("radarr: %d downloads", n)
	}
}

func TestBestCopy(t *testing.T) {
	a, b := jfItem{ID: "a"}, jfItem{ID: "b"}
	b.UserData.Played = true
	if got, ok := bestCopy([]jfItem{a, b}); !ok || got.ID != "b" {
		t.Fatal(got)
	}
	if _, ok := bestCopy(nil); ok {
		t.Fatal("achou onde não há")
	}
}

func TestOneNamePerTitle(t *testing.T) {
	f := newFake(t)
	c := f.start(t, nil)
	c.login()
	v := get[ArrView](c, "/api/sonarr") // no Sonarr ela se chama "Título Diferente"
	if v.Missing.Items[0].Title != "A Oficina das Marés" || v.Downloading.Items[0].Title != "A Oficina das Marés" || v.Downloading.Items[1].Title != "Recém-chegada" {
		t.Fatalf("%+v %+v", v.Missing.Items[0], v.Downloading.Items)
	}
}

// "Já vi" numa série marca só o que faltava, e o Desfazer devolve a posição.
func TestSeenAndUndo(t *testing.T) {
	f := newFake(t)
	type st struct {
		played bool
		ticks  int64
	}
	var mu sync.Mutex
	items := map[string]*st{hid(1): {true, 0}, hid(2): {false, 700}, hid(3): {false, 0}}
	var bad []string
	jf := swap(t, f.jf.URL, func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		p := r.URL.Path
		if r.Method == "GET" && p == "/Items" && r.URL.Query().Get("ids") != "" {
			return reply(w, obj{"Items": []obj{{"Id": hid(101), "Type": "Series"}}})
		}
		if r.Method == "GET" && p == "/Shows/"+hid(101)+"/Episodes" {
			l := []obj{}
			for _, id := range []string{hid(1), hid(2), hid(3)} {
				l = append(l, obj{"Id": id, "Type": "Episode", "UserData": obj{"Played": items[id].played, "PlaybackPositionTicks": items[id].ticks}})
			}
			return reply(w, obj{"Items": l})
		}
		if r.Method == "GET" || strings.HasPrefix(p, "/Users/") {
			return false
		}
		if r.URL.Query().Get("userId") != adminID || !strings.Contains(r.Header.Get("Authorization"), userTok) {
			bad = append(bad, p)
		}
		it := items[strings.Split(p, "/")[2]]
		switch {
		case r.Method == "POST" && strings.HasPrefix(p, "/UserPlayedItems/"):
			*it = st{true, 0}
		case r.Method == "DELETE" && strings.HasPrefix(p, "/UserPlayedItems/"):
			*it = st{false, 0}
		case r.Method == "POST" && strings.HasSuffix(p, "/UserData"):
			var in struct{ PlaybackPositionTicks int64 }
			_ = json.NewDecoder(r.Body).Decode(&in)
			it.ticks = in.PlaybackPositionTicks
		default:
			bad = append(bad, r.Method+" "+p)
		}
		return reply(w, obj{})
	})
	c := f.start(t, map[string]string{"JELLYFIN_URL": jf})
	if code, _, _ := c.do("POST", "/api/seen", obj{"ids": []string{hid(101)}}); code != 401 {
		t.Fatalf("sem login: %d", code)
	}
	c.login()
	for _, ids := range [][]string{{}, {"../x"}, {hid(1) + "?a"}} {
		if code, _, _ := c.do("POST", "/api/seen", obj{"ids": ids}); code != 400 {
			t.Fatalf("%v: %d", ids, code)
		}
	}
	if code, _, _ := c.do("POST", "/api/seen", obj{"ids": []string{hid(101)}}, "Sec-Fetch-Site", "cross-site"); code != 403 {
		t.Fatalf("outro site: %d", code)
	}
	code, body, _ := c.do("POST", "/api/seen", obj{"ids": []string{hid(101)}})
	var res seenResult
	if json.Unmarshal([]byte(body), &res) != nil || code != 200 || len(res.Items) != 2 || res.Failed != 0 {
		t.Fatalf("%d %s", code, body)
	}
	for id, x := range items {
		if !x.played {
			t.Fatalf("%s não ficou visto", id)
		}
	}
	if code, body, _ = c.do("POST", "/api/unseen", obj{"items": res.Items}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if !items[hid(1)].played || items[hid(2)].played || items[hid(2)].ticks != 700 || items[hid(3)].played || len(bad) > 0 {
		t.Fatalf("%+v %+v %+v %v", *items[hid(1)], *items[hid(2)], *items[hid(3)], bad)
	}
}
