package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"sync"
	"time"
)

type arrSeries struct {
	ID     int    `json:"id"`
	Title  string `json:"title"`
	Slug   string `json:"titleSlug"`
	Year   int    `json:"year"`
	TvdbID int    `json:"tvdbId"`
	TmdbID int    `json:"tmdbId"`
	ImdbID string `json:"imdbId"`
}

type arrEpisode struct {
	ID       int       `json:"id"`
	SeriesID int       `json:"seriesId"`
	TvdbID   int       `json:"tvdbId"`
	Season   int       `json:"seasonNumber"`
	Episode  int       `json:"episodeNumber"`
	Title    string    `json:"title"`
	AirDate  time.Time `json:"airDateUtc"`
	HasFile  bool      `json:"hasFile"`
}

type arrHistory struct {
	SeriesID  int         `json:"seriesId"`
	EpisodeID int         `json:"episodeId"`
	Date      time.Time   `json:"date"`
	Episode   *arrEpisode `json:"episode"`
}

type arrQueueItem struct {
	ID         int         `json:"id"`
	SeriesID   int         `json:"seriesId"`
	EpisodeID  int         `json:"episodeId"`
	MovieID    int         `json:"movieId"`
	Season     int         `json:"seasonNumber"`
	Episode    *arrEpisode `json:"episode"`
	Size       float64     `json:"size"`
	SizeLeft   float64     `json:"sizeleft"`
	TimeLeft   string      `json:"timeleft"`
	Status     string      `json:"status"`
	State      string      `json:"trackedDownloadState"`
	Health     string      `json:"trackedDownloadStatus"`
	DownloadID string      `json:"downloadId"`
	Album      *arrAlbum   `json:"album"` // só o Lidarr
	Artist     *struct {
		Name string `json:"artistName"`
	} `json:"artist"`
}

type arrPage[T any] struct {
	Total   int `json:"totalRecords"`
	Records []T `json:"records"`
}

type arrMovie struct {
	ID        int    `json:"id"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	TmdbID    int    `json:"tmdbId"`
	ImdbID    string `json:"imdbId"`
	HasFile   bool   `json:"hasFile"`
	Monitored bool   `json:"monitored"`
	Available bool   `json:"isAvailable"`
	File      *struct {
		Added time.Time `json:"dateAdded"`
	} `json:"movieFile"`
}

// ArrView serve ao Sonarr, ao Radarr e ao Lidarr. JellyfinDown avisa que "visto ou não"
// está desconhecido, e não que tudo está por ver.
type ArrView struct {
	Arrived      *Block `json:"arrived"`
	Downloading  *Block `json:"downloading"`
	Missing      *Block `json:"missing"`
	Upcoming     *Block `json:"upcoming,omitempty"`
	JellyfinDown bool   `json:"jellyfinDown"`
	Limited      bool   `json:"limited"` // a pessoa só vê o que existe no Jellyfin dela
}

func arrGet[T any](ctx context.Context, a *app, u *upstream, path string, q url.Values) (T, error) {
	key := u.src.Name + "|" + path
	key += "?" + q.Encode()
	return cached(ctx, a.cache, key, func(ctx context.Context) (T, error) {
		var v T
		err := u.json(ctx, http.MethodGet, path, q, nil, "", &v)
		return v, err
	})
}

// seesAll diz se a pessoa pode ver títulos fora das bibliotecas dela. Sem o
// Jellyfin para confirmar, vale o que ele disse no login.
func (a *app) seesAll(ctx context.Context, s *Session) (bool, error) {
	me, err := a.me(ctx, s)
	if errors.Is(err, errAuth) {
		return false, err
	}
	return a.cfg.ArrForAll || (err == nil && me.Policy.Admin) || (err != nil && s.Admin), nil
}

// maySeePoster impede que trocar o número no endereço da imagem revele um
// título que a pessoa não tem no Jellyfin. Na dúvida, recusa.
func (a *app) maySeePoster(ctx context.Context, s *Session, source, id string) bool {
	full, err := a.seesAll(ctx, s)
	if err != nil || full {
		return err == nil
	}
	n, _ := strconv.Atoi(id)
	if source == "lidarr" {
		return a.maySeeCover(ctx, s, n)
	}
	if source == "sonarr" {
		list, err := arrGet[[]arrSeries](ctx, a, a.sonarr, "/api/v3/series", nil)
		mine, jfErr := a.allSeries(ctx, s)
		if err != nil || jfErr != nil {
			return false
		}
		for _, x := range list {
			if x.ID == n {
				return len(newLibrary(mine).find(x.TvdbID, x.TmdbID, x.ImdbID)) > 0
			}
		}
		return false
	}
	list, err := arrGet[[]arrMovie](ctx, a, a.radarr, "/api/v3/movie", nil)
	mine, jfErr := a.allMovies(ctx, s)
	if err != nil || jfErr != nil {
		return false
	}
	for _, m := range list {
		if m.ID == n {
			return len(newLibrary(mine).find(0, m.TmdbID, m.ImdbID)) > 0
		}
	}
	return false
}

// arrQueue lê a fila inteira, página por página: um total cortado seria um
// número errado na tela. Ordena por título porque o padrão (tempo restante) muda
// a cada segundo e faria itens trocarem de página no meio da leitura.
func arrQueue(ctx context.Context, a *app, u *upstream, path string, extra url.Values) ([]arrQueueItem, error) {
	const size, maxPages = 500, 20
	var all []arrQueueItem
	seen := map[int]bool{}
	for page := 1; page <= maxPages; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(size)}, "sortKey": {"title"}, "sortDirection": {"ascending"}}
		for k, v := range extra {
			q[k] = v
		}
		p, err := arrGet[arrPage[arrQueueItem]](ctx, a, u, path, q)
		if err != nil {
			return nil, err
		}
		for _, x := range p.Records { // a fila anda entre uma página e outra
			if x.ID == 0 || !seen[x.ID] {
				seen[x.ID] = true
				all = append(all, x)
			}
		}
		if len(p.Records) == 0 || page*size >= p.Total {
			break
		}
	}
	return all, nil
}

// jfName dá ao título o nome que a pessoa vê no Jellyfin, quando ele existe lá:
// a mesma obra não aparece com dois nomes na mesma tela.
func jfName(found []jfItem, fallback string) string {
	if len(found) > 0 && found[0].Name != "" {
		return found[0].Name
	}
	return fallback
}

func queueStatus(q arrQueueItem) string {
	switch {
	case q.Health == "error" || q.State == "importBlocked" || q.State == "failed" || q.State == "failedPending" || q.Status == "failed" ||
		q.State == "importFailed" || q.State == "downloadFailed" || q.State == "downloadFailedPending": // nomes do Lidarr
		return "blocked"
	case q.State == "importing" || q.State == "importPending" || q.State == "imported":
		return "importing"
	case q.Status == "paused":
		return "paused"
	case q.Status == "queued" || q.Status == "delay":
		return "queued"
	case q.Health == "warning" || q.Status == "warning":
		return "stalled"
	}
	return "downloading"
}

func queueCard(c Card, q arrQueueItem) Card {
	c.Status = queueStatus(q)
	if q.Size > 0 {
		c.Progress = (q.Size - q.SizeLeft) * 100 / q.Size
	}
	if c.Status == "downloading" {
		c.TimeLeft = q.TimeLeft
	}
	return c
}

func (a *app) sonarrView(ctx context.Context, s *Session) (*ArrView, error) {
	src := a.cfg.Sonarr
	full, err := a.seesAll(ctx, s)
	if err != nil {
		return nil, err
	}
	list, err := arrGet[[]arrSeries](ctx, a, a.sonarr, "/api/v3/series", nil)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]arrSeries, len(list))
	for _, x := range list {
		byID[x.ID] = x
	}
	mine, jfErr := a.allSeries(ctx, s)
	lib := newLibrary(mine)
	card := func(e arrEpisode) (Card, bool) {
		x, ok := byID[e.SeriesID]
		if !ok {
			return Card{}, false
		}
		return Card{Kind: "episode", Title: jfName(lib.find(x.TvdbID, x.TmdbID, x.ImdbID), x.Title), Season: e.Season, Episode: e.Episode, Name: e.Title,
			Poster: "/img/sonarr/" + strconv.Itoa(x.ID), Link: src.PublicURL + "/series/" + url.PathEscape(x.Slug), OpensIn: "sonarr"}, true
	}

	v := &ArrView{Limited: !full, JellyfinDown: jfErr != nil}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	var wg sync.WaitGroup
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	run(func() { a.sonarrArrived(ctx, s, v, full, byID, lib, card, today) })
	if full {
		queue := url.Values{"includeEpisode": {"true"}, "includeUnknownSeriesItems": {"false"}}
		run(func() {
			records, err := arrQueue(ctx, a, a.sonarr, "/api/v3/queue", queue)
			if err != nil {
				return
			}
			b := &Block{Items: []Card{}}
			at := map[string]int{}
			for _, q := range records { // temporada inteira = um download com muitos episódios
				if i, ok := at[q.DownloadID]; ok && q.DownloadID != "" {
					b.Items[i].Count++
					continue
				}
				e := arrEpisode{SeriesID: q.SeriesID, Season: q.Season}
				if q.Episode != nil {
					e = *q.Episode
					e.SeriesID = q.SeriesID
				}
				if c, ok := card(e); ok {
					at[q.DownloadID] = len(b.Items)
					c.Count = 1
					b.Items = append(b.Items, queueCard(c, q))
				}
			}
			b.Total = len(b.Items)
			v.Downloading = b
		})
		run(func() {
			p, err := arrGet[arrPage[arrEpisode]](ctx, a, a.sonarr, "/api/v3/wanted/missing", url.Values{
				"pageSize": {"300"}, "monitored": {"true"}, "sortKey": {"episodes.airDateUtc"}, "sortDirection": {"descending"}})
			if err != nil {
				return
			}
			b := &Block{Items: []Card{}, Total: p.Total}
			for _, e := range p.Records {
				if c, ok := card(e); ok {
					t := e.AirDate
					c.Date = &t
					b.Items = append(b.Items, c)
				}
			}
			v.Missing = b
		})
		run(func() {
			eps, err := arrGet[[]arrEpisode](ctx, a, a.sonarr, "/api/v3/calendar", url.Values{
				"start": {today.Format(time.RFC3339)}, "end": {today.AddDate(0, 0, a.cfg.UpcomingDays+1).Format(time.RFC3339)}})
			if err != nil {
				return
			}
			b := &Block{Items: []Card{}}
			for _, e := range eps {
				if e.HasFile || e.AirDate.Before(time.Now()) {
					continue
				}
				if c, ok := card(e); ok {
					t := e.AirDate
					c.Date = &t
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

func (a *app) sonarrArrived(ctx context.Context, s *Session, v *ArrView, full bool, byID map[int]arrSeries, lib library,
	card func(arrEpisode) (Card, bool), today time.Time) {

	hist, err := arrGet[[]arrHistory](ctx, a, a.sonarr, "/api/v3/history/since", url.Values{
		"date": {today.AddDate(0, 0, -a.cfg.ArrivalDays).Format(time.RFC3339)}, "eventType": {"downloadFolderImported"}, "includeEpisode": {"true"}})
	if err != nil {
		return
	}
	// O mesmo episódio pode ter sido importado mais de uma vez (troca por
	// versão melhor): vale a primeira chegada dentro da janela.
	first := map[int]arrHistory{}
	for _, h := range hist {
		if h.Episode == nil || !h.Episode.HasFile {
			continue
		}
		if old, ok := first[h.EpisodeID]; !ok || h.Date.Before(old.Date) {
			first[h.EpisodeID] = h
		}
	}
	// Só busca episódios das séries que receberam algo: em biblioteca grande,
	// ler todos os episódios custaria caro em memória e tempo.
	type jfEps struct {
		mu     sync.Mutex
		byTvdb map[string][]jfItem
		byNum  map[string][]jfItem
		err    error
	}
	eps := map[int]*jfEps{}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, h := range first {
		if _, ok := eps[h.SeriesID]; ok || v.JellyfinDown {
			continue
		}
		x := byID[h.SeriesID]
		copies := lib.find(x.TvdbID, x.TmdbID, x.ImdbID)
		if len(copies) == 0 {
			eps[h.SeriesID] = nil
			continue
		}
		r := &jfEps{byTvdb: map[string][]jfItem{}, byNum: map[string][]jfItem{}}
		eps[h.SeriesID] = r
		for _, match := range copies { // a série pode estar dividida entre bibliotecas
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				q := url.Values{"userId": {s.UserID}, "enableUserData": {"true"}, "enableImages": {"false"}, "isMissing": {"false"}, "fields": {"ProviderIds"}}
				l, err := a.jfItems(ctx, s, "/Shows/"+match.ID+"/Episodes", q)
				r.mu.Lock()
				defer r.mu.Unlock()
				if err != nil {
					r.err = err
					return
				}
				for _, it := range l.Items {
					if id := it.Providers["Tvdb"]; id != "" {
						r.byTvdb[id] = append(r.byTvdb[id], it)
					}
					for n := it.Episode; n <= max(it.Episode, it.EpisodeEnd); n++ {
						k := fmt.Sprintf("%d-%d", it.Season, n)
						r.byNum[k] = append(r.byNum[k], it)
					}
				}
			}()
		}
	}
	wg.Wait()

	if v.JellyfinDown && !full {
		return // não dá para saber o que é dela
	}
	b := &Block{Items: []Card{}}
	for _, h := range first {
		c, ok := card(*h.Episode)
		if e := *h.Episode; !ok && e.SeriesID == 0 {
			e.SeriesID = h.SeriesID
			c, ok = card(e)
		}
		if !ok {
			continue
		}
		t := h.Date
		c.Date = &t
		r := eps[h.SeriesID]
		switch {
		case v.JellyfinDown || (r != nil && r.err != nil):
			c.Seen = "unknown"
		case r == nil:
			c.Seen = "absent"
		default:
			it, found := bestCopy(r.byTvdb[strconv.Itoa(h.Episode.TvdbID)])
			if !found { // mesma série (casada por ID): número do episódio desempata
				it, found = bestCopy(r.byNum[fmt.Sprintf("%d-%d", h.Episode.Season, h.Episode.Episode)])
			}
			if !found {
				c.Seen = "absent"
			} else if it.UserData.Played {
				continue
			} else {
				c.ID, c.Seen, c.Link, c.OpensIn, c.Progress = it.ID, "no", a.jfLink(it.ID), "jellyfin", it.UserData.Percent
			}
		}
		if c.Seen == "unknown" && !full {
			return // sem saber o que é dela: "não consegui ler", nunca lista vazia
		}
		if c.Seen != "no" && !full {
			continue
		}
		b.Items = append(b.Items, c)
	}
	sort.Slice(b.Items, func(i, j int) bool { return b.Items[i].Date.After(*b.Items[j].Date) })
	b.Total = len(b.Items)
	if len(b.Items) > listCap {
		b.Items = b.Items[:listCap]
	}
	v.Arrived = b
}

func (a *app) radarrView(ctx context.Context, s *Session) (*ArrView, error) {
	src := a.cfg.Radarr
	full, err := a.seesAll(ctx, s)
	if err != nil {
		return nil, err
	}
	list, err := arrGet[[]arrMovie](ctx, a, a.radarr, "/api/v3/movie", nil)
	if err != nil {
		return nil, err
	}
	v := &ArrView{Limited: !full}
	var lib library
	if l, err := a.allMovies(ctx, s); err != nil {
		v.JellyfinDown = true
	} else {
		lib = newLibrary(l)
	}
	card := func(m arrMovie) Card {
		return Card{Kind: "movie", Title: jfName(lib.find(0, m.TmdbID, m.ImdbID), m.Title), Year: m.Year, Poster: "/img/radarr/" + strconv.Itoa(m.ID),
			Link: src.PublicURL + "/movie/" + strconv.Itoa(m.TmdbID), OpensIn: "radarr"}
	}

	inQueue := map[int]bool{}
	byID := make(map[int]arrMovie, len(list))
	for _, m := range list {
		byID[m.ID] = m
	}
	if full {
		records, err := arrQueue(ctx, a, a.radarr, "/api/v3/queue", url.Values{"includeUnknownMovieItems": {"false"}})
		if err == nil {
			b := &Block{Items: []Card{}}
			for _, q := range records {
				if m, ok := byID[q.MovieID]; ok && !inQueue[m.ID] {
					inQueue[m.ID] = true
					b.Items = append(b.Items, queueCard(card(m), q))
				}
			}
			b.Total = len(b.Items)
			v.Downloading = b
		}
	}

	cutoff := time.Now().AddDate(0, 0, -a.cfg.ArrivalDays)
	arrived, missing := &Block{Items: []Card{}}, &Block{Items: []Card{}}
	for _, m := range list {
		c := card(m)
		switch {
		case m.HasFile && m.File != nil && m.File.Added.After(cutoff):
			t := m.File.Added
			c.Date = &t
			it, found := bestCopy(lib.find(0, m.TmdbID, m.ImdbID))
			switch {
			case v.JellyfinDown:
				c.Seen = "unknown"
			case !found:
				c.Seen = "absent"
			case it.UserData.Played:
				continue
			default:
				c.ID, c.Seen, c.Link, c.OpensIn, c.Progress = it.ID, "no", a.jfLink(it.ID), "jellyfin", it.UserData.Percent
			}
			if c.Seen == "no" || full {
				arrived.Items = append(arrived.Items, c)
			}
		case !m.HasFile && m.Monitored && !inQueue[m.ID]:
			c.Released = m.Available
			missing.Items = append(missing.Items, c)
		}
	}
	sort.Slice(arrived.Items, func(i, j int) bool { return arrived.Items[i].Date.After(*arrived.Items[j].Date) })
	sort.SliceStable(missing.Items, func(i, j int) bool { // os que já saíram primeiro
		x, y := missing.Items[i], missing.Items[j]
		if x.Released != y.Released {
			return x.Released
		}
		return x.Year > y.Year
	})
	arrived.Total, missing.Total = len(arrived.Items), len(missing.Items)
	if len(missing.Items) > listCap {
		missing.Items = missing.Items[:listCap]
	}
	if full || !v.JellyfinDown {
		v.Arrived = arrived
	}
	if full {
		v.Missing = missing
	}
	return v, nil
}
