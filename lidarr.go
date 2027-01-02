package main

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// O que só o Lidarr sabe da música: o que importou, o que está baixando e o que
// falta. O que já está no Jellyfin, e o que a pessoa ouviu, vem de music.go.
type arrAlbum struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	ForeignID string    `json:"foreignAlbumId"` // grupo de lançamento no MusicBrainz
	Release   time.Time `json:"releaseDate"`
	Artist    *struct {
		Name string `json:"artistName"`
	} `json:"artist"`
	Stats struct {
		Files  int `json:"trackFileCount"`
		Tracks int `json:"trackCount"`
	} `json:"statistics"`
	Editions []struct {
		ForeignID string `json:"foreignReleaseId"`
	} `json:"releases"`
	Images []struct {
		Type string `json:"coverType"`
	} `json:"images"`
}

type arrTrackHistory struct {
	AlbumID int       `json:"albumId"`
	Date    time.Time `json:"date"`
}

// albumLibrary cruza por identificador do MusicBrainz, nunca por nome: discos
// diferentes com o mesmo nome são comuns. O grupo de lançamento junta todas as
// edições de um disco; a edição só vale quando o arquivo não traz o grupo.
type albumLibrary struct{ group, edition map[string]jfItem }

func newAlbumLibrary(l jfList) albumLibrary {
	lib := albumLibrary{map[string]jfItem{}, map[string]jfItem{}}
	put := func(m map[string]jfItem, id string, it jfItem) {
		id = strings.ToLower(id)
		if _, ok := m[id]; !ok && id != "" {
			m[id] = it
		}
	}
	for _, it := range l.Items {
		if g := it.Providers["MusicBrainzReleaseGroup"]; g != "" {
			put(lib.group, g, it)
		} else {
			put(lib.edition, it.Providers["MusicBrainzAlbum"], it)
		}
	}
	return lib
}

func (l albumLibrary) find(x arrAlbum) (jfItem, bool) {
	if it, ok := l.group[strings.ToLower(x.ForeignID)]; ok {
		return it, true
	}
	for _, e := range x.Editions {
		if it, ok := l.edition[strings.ToLower(e.ForeignID)]; ok {
			return it, true
		}
	}
	return jfItem{}, false
}

// albumsByID lê só os discos pedidos: a lista inteira do Lidarr passa de 6 KB
// por disco e não caberia no teto de memória numa coleção grande.
func (a *app) albumsByID(ctx context.Context, ids []int) ([]arrAlbum, error) {
	const size = 50
	sort.Ints(ids)
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		out   []arrAlbum
		first error
		sem   = make(chan struct{}, 3)
	)
	for start := 0; start < len(ids); start += size {
		q := url.Values{}
		for _, id := range ids[start:min(start+size, len(ids))] {
			q.Add("albumIds", strconv.Itoa(id))
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			l, err := arrGet[[]arrAlbum](ctx, a, a.lidarr, "/api/v1/album", q)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				first = err
				return
			}
			out = append(out, l...)
		}()
	}
	wg.Wait()
	return out, first
}

// maySeeCover: a capa só sai para quem tem o disco no Jellyfin dele.
func (a *app) maySeeCover(ctx context.Context, s *Session, id int) bool {
	list, err := a.albumsByID(ctx, []int{id})
	mine, jfErr := a.allAlbums(ctx, s)
	if err != nil || jfErr != nil || len(list) != 1 || list[0].ID != id {
		return false
	}
	_, ok := newAlbumLibrary(mine).find(list[0])
	return ok
}

func (a *app) albumCard(x arrAlbum) Card {
	c := Card{Kind: "album", Title: x.Title, Tracks: x.Stats.Tracks, Have: x.Stats.Files,
		Link: a.cfg.Lidarr.PublicURL + "/album/" + url.PathEscape(x.ForeignID), OpensIn: "lidarr"}
	if x.Artist != nil {
		c.Name = x.Artist.Name
	}
	if !x.Release.IsZero() {
		c.Year = x.Release.UTC().Year()
	}
	for _, i := range x.Images {
		if i.Type == "cover" {
			c.Poster = "/img/lidarr/" + strconv.Itoa(x.ID)
		}
	}
	return c
}

// releaseDay: o Lidarr guarda só o dia, como meia-noite em UTC. Ao meio-dia o
// navegador mostra o mesmo dia em qualquer fuso, e não a véspera.
func releaseDay(x arrAlbum) *time.Time {
	if x.Release.IsZero() {
		return nil
	}
	t := x.Release.UTC().Truncate(24 * time.Hour).Add(12 * time.Hour)
	return &t
}

func (a *app) lidarrView(ctx context.Context, s *Session) (*ArrView, error) {
	full, err := a.seesAll(ctx, s)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	today := now.UTC().Truncate(24 * time.Hour)
	// O histórico vem primeiro: se o Lidarr não responde, a seção inteira avisa.
	hist, err := arrGet[[]arrTrackHistory](ctx, a, a.lidarr, "/api/v1/history/since", url.Values{
		"date": {today.AddDate(0, 0, -a.cfg.ArrivalDays).Format(time.RFC3339)}, "eventType": {"trackFileImported"}})
	if err != nil {
		return nil, err
	}
	v := &ArrView{Limited: !full}
	var wg sync.WaitGroup
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	run(func() { a.lidarrArrived(ctx, s, v, full, hist) })
	if full {
		run(func() {
			records, err := arrQueue(ctx, a, a.lidarr, "/api/v1/queue", url.Values{
				"includeAlbum": {"true"}, "includeArtist": {"true"}, "includeUnknownArtistItems": {"false"}})
			if err != nil {
				return
			}
			b, seen := &Block{Items: []Card{}}, map[int]bool{}
			for _, q := range records {
				if q.Album == nil || seen[q.Album.ID] {
					continue
				}
				seen[q.Album.ID] = true
				x := *q.Album
				if x.Artist == nil {
					x.Artist = q.Artist
				}
				b.Items = append(b.Items, queueCard(a.albumCard(x), q))
			}
			b.Total = len(b.Items)
			v.Downloading = b
		})
		run(func() {
			p, err := arrGet[arrPage[arrAlbum]](ctx, a, a.lidarr, "/api/v1/wanted/missing", url.Values{"pageSize": {strconv.Itoa(listCap)},
				"includeArtist": {"true"}, "monitored": {"true"}, "sortKey": {"albums.releaseDate"}, "sortDirection": {"descending"}})
			if err != nil {
				return
			}
			b := &Block{Items: []Card{}, Total: p.Total}
			for _, x := range p.Records {
				c := a.albumCard(x)
				c.Date = releaseDay(x)
				b.Items = append(b.Items, c)
			}
			v.Missing = b
		})
		run(func() {
			list, err := arrGet[[]arrAlbum](ctx, a, a.lidarr, "/api/v1/calendar", url.Values{"includeArtist": {"true"},
				"start": {today.Format(time.RFC3339)}, "end": {today.AddDate(0, 0, a.cfg.UpcomingDays).Format(time.RFC3339)}})
			if err != nil {
				return
			}
			b := &Block{Items: []Card{}}
			for _, x := range list {
				if x.Release.After(now) && x.Stats.Files == 0 { // o que já saiu está em "sem arquivo"
					c := a.albumCard(x)
					c.Date = releaseDay(x)
					b.Items = append(b.Items, c)
				}
			}
			sort.SliceStable(b.Items, func(i, j int) bool { return b.Items[i].Date.Before(*b.Items[j].Date) })
			b.Total = len(b.Items)
			v.Upcoming = b
		})
	}
	wg.Wait()
	return v, nil
}

func (a *app) lidarrArrived(ctx context.Context, s *Session, v *ArrView, full bool, hist []arrTrackHistory) {
	// Um registro por faixa: o disco chegou quando a primeira faixa dele chegou.
	first := map[int]time.Time{}
	for _, h := range hist {
		if old, ok := first[h.AlbumID]; h.AlbumID > 0 && (!ok || h.Date.Before(old)) {
			first[h.AlbumID] = h.Date
		}
	}
	mine, jfErr := a.allAlbums(ctx, s)
	v.JellyfinDown = jfErr != nil
	if v.JellyfinDown && !full {
		return // sem saber o que é dela: "não consegui ler", nunca lista vazia
	}
	ids := make([]int, 0, len(first))
	for id := range first {
		ids = append(ids, id)
	}
	list, err := a.albumsByID(ctx, ids)
	if err != nil {
		return
	}
	lib := newAlbumLibrary(mine)
	b := &Block{Items: []Card{}}
	for _, x := range list {
		t, ok := first[x.ID]
		if !ok || x.Stats.Files == 0 { // apagado depois de chegar
			continue
		}
		c := a.albumCard(x)
		c.Date = &t
		it, found := lib.find(x)
		switch {
		case v.JellyfinDown:
			c.Seen = "unknown"
		case found:
			c.Link, c.OpensIn = a.jfLink(it.ID), "jellyfin"
			if it.Name != "" {
				c.Title = it.Name
			}
		case full:
			c.Seen = "absent"
		default:
			continue
		}
		b.Items = append(b.Items, c)
	}
	sort.Slice(b.Items, func(i, j int) bool { // o link desempata: a ordem não muda de uma leitura para outra
		x, y := b.Items[i], b.Items[j]
		return x.Date.After(*y.Date) || (x.Date.Equal(*y.Date) && x.Link < y.Link)
	})
	b.Total = len(b.Items)
	if len(b.Items) > listCap {
		b.Items = b.Items[:listCap]
	}
	v.Arrived = b
}

func (a *app) handleLidarr(w http.ResponseWriter, r *http.Request, s *Session) {
	if !a.cfg.Lidarr.Enabled() {
		writeJSON(w, 404, map[string]string{"error": "disabled"})
		return
	}
	v, err := a.lidarrView(r.Context(), s)
	a.reply(w, r, a.cfg.Lidarr, v, err)
}
