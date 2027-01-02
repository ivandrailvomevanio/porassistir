package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Jellyfin de mentira com biblioteca de música: discos com e sem capa, faixa
// solta, disco já começado e uma abertura de série, que não é música.
func musicOnlyEnv(t *testing.T, f *fake, collection string, posts *[]string) map[string]string {
	list := func(v ...obj) obj { return obj{"Items": v, "TotalRecordCount": len(v)} }
	jf := swap(t, f.jf.URL, func(w http.ResponseWriter, r *http.Request) bool {
		q := r.URL.Query()
		switch {
		case f.down["jellyfin"]:
			return false
		case r.URL.Path == "/UserViews":
			return reply(w, list(obj{"Id": hid(1), "Name": "Filmes", "CollectionType": "movies"}, obj{"Id": hid(2), "Name": "Músicas", "CollectionType": collection}))
		case strings.HasPrefix(r.URL.Path, "/UserPlayedItems/"):
			*posts = append(*posts, r.Method+strings.TrimPrefix(r.URL.Path, "/UserPlayedItems/"))
			return reply(w, obj{})
		case r.URL.Path != "/Items":
			return false
		case q.Get("ids") != "":
			return reply(w, list(obj{"Id": hid(901), "Type": "MusicAlbum"}))
		case q.Get("albumIds") == hid(901):
			return reply(w, list(obj{"Id": hid(911), "Type": "Audio", "UserData": obj{"Played": true}}, obj{"Id": hid(912), "Type": "Audio", "UserData": obj{"Played": false}},
				obj{"Id": hid(913), "Type": "Audio", "UserData": obj{"Played": false}}))
		case q.Get("includeItemTypes") == "MusicAlbum":
			return reply(w, list(
				obj{"Id": hid(901), "Name": "Novo", "Type": "MusicAlbum", "AlbumArtist": "Banda Um", "DateCreated": "2026-01-03T00:00:00Z", "ImageTags": obj{"Primary": "x"}},
				obj{"Id": hid(902), "Name": "Começado", "Type": "MusicAlbum", "AlbumArtist": "Banda Dois", "DateCreated": "2026-01-01T00:00:00Z"}))
		case q.Get("includeItemTypes") == "Audio" && q.Get("isPlayed") == "true":
			return reply(w, list(obj{"Id": hid(921), "Type": "Audio", "AlbumId": hid(902)}, obj{"Id": hid(931), "Type": "Audio"}))
		case q.Get("includeItemTypes") == "Audio" && q.Get("parentId") == hid(2):
			return reply(w, list(obj{"Id": hid(931), "Name": "Solta Ouvida", "Type": "Audio", "DateCreated": "2026-01-04T00:00:00Z", "UserData": obj{"Played": true}},
				obj{"Id": hid(932), "Name": "Solta", "Type": "Audio", "AlbumArtist": "Alguém", "DateCreated": "2026-01-02T00:00:00Z"}))
		case q.Get("includeItemTypes") == "Audio":
			t.Errorf("pediu faixas fora da biblioteca de música: %s", r.URL)
		}
		return false
	})
	return map[string]string{"JELLYFIN_URL": jf}
}

func names(b *Block) string {
	out := []string{}
	for _, c := range b.Items {
		out = append(out, c.Kind+":"+c.Title+":"+c.Seen)
	}
	return strings.Join(out, ",")
}

func TestMusicFromJellyfinWithoutLidarr(t *testing.T) {
	f := newFake(t)
	var posts []string
	c := f.start(t, musicOnlyEnv(t, f, "music", &posts))
	c.login()
	v := get[MusicView](c, "/api/music")
	if !v.Library || names(v.Added) != "track:Solta Ouvida:,album:Novo:no,track:Solta:no,album:Começado:" || v.Added.Total != 4 {
		t.Fatalf("adicionadas: %s %d", names(v.Added), v.Added.Total)
	}
	if names(v.Unheard) != "album:Novo:no,track:Solta:no" || *v.UnheardAlbums != 1 || *v.UnheardTracks != 1 {
		t.Fatalf("por ouvir: %s", names(v.Unheard))
	}
	if x := v.Added.Items[1]; x.Name != "Banda Um" || x.Poster == "" || x.OpensIn != "jellyfin" || x.ID != hid(901) {
		t.Fatalf("%+v", x)
	}
	if v.Added.Items[3].Poster != "" {
		t.Fatal("inventou capa")
	}
}

func TestHeardMarksOnlyWhatWasMissing(t *testing.T) {
	f := newFake(t)
	var posts []string
	c := f.start(t, musicOnlyEnv(t, f, "music", &posts))
	c.login()
	code, body, _ := c.do("POST", "/api/seen", obj{"ids": []string{hid(901)}})
	if code != 200 || len(posts) != 2 || strings.Contains(strings.Join(posts, ""), hid(911)) {
		t.Fatalf("%d %s %v", code, body, posts)
	}
	posts = nil
	code, _, _ = c.do("POST", "/api/unseen", obj{"items": []obj{{"id": hid(912)}, {"id": hid(913)}}})
	if code != 200 || len(posts) != 2 || !strings.HasPrefix(posts[0], "DELETE") {
		t.Fatalf("desfazer: %d %v", code, posts)
	}
}

func TestMusicAbsentOrUnreadable(t *testing.T) {
	f := newFake(t)
	var posts []string
	c := f.start(t, musicOnlyEnv(t, f, "tvshows", &posts))
	c.login()
	if v := get[MusicView](c, "/api/music"); v.Library || v.Added != nil || v.UnheardAlbums != nil {
		t.Fatalf("sem biblioteca de música: %+v", v)
	}
	f = newFake(t)
	c = f.start(t, musicOnlyEnv(t, f, "music", &posts))
	c.login()
	f.down["jellyfin"] = true
	if code, body, _ := c.do("GET", "/api/music", nil); code != 502 {
		t.Fatalf("Jellyfin fora virou resposta: %d %s", code, body)
	}
}

func TestPagesReadsEverything(t *testing.T) {
	f := newFake(t)
	n := 0
	jf := swap(t, f.jf.URL, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("includeItemTypes") != "Audio" {
			return false
		}
		size := heardPag
		if n++; n == 3 {
			size = 5
		}
		out := make([]obj, size)
		for i := range out {
			out[i] = obj{"Id": hid(i), "AlbumId": hid(n*heardPag + i)}
		}
		return reply(w, obj{"Items": out})
	})
	c := f.start(t, map[string]string{"JELLYFIN_URL": jf})
	total := 0
	if err := c.app.pages(t.Context(), &Session{UserID: adminID}, url.Values{}, func(jfItem) { total++ }); err != nil || total != 2*heardPag+5 {
		t.Fatal(total, err)
	}
}
