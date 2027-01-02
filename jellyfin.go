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

// Só os campos usados: a decodificação descarta o resto, e é isso que mantém a
// memória baixa em bibliotecas grandes.
type jfItem struct {
	ID              string            `json:"Id"`
	Name            string            `json:"Name"`
	Type            string            `json:"Type"`
	Year            int               `json:"ProductionYear"`
	SeriesID        string            `json:"SeriesId"`
	SeriesName      string            `json:"SeriesName"`
	Season          int               `json:"ParentIndexNumber"`
	Episode         int               `json:"IndexNumber"`
	EpisodeEnd      int               `json:"IndexNumberEnd"`
	Created         time.Time         `json:"DateCreated"`
	RunTimeTicks    int64             `json:"RunTimeTicks"`
	Location        string            `json:"LocationType"`
	Providers       map[string]string `json:"ProviderIds"`
	ImageTags       map[string]string `json:"ImageTags"`
	SeriesPosterTag string            `json:"SeriesPrimaryImageTag"`
	AlbumID         string            `json:"AlbumId"`
	AlbumArtist     string            `json:"AlbumArtist"`
	Collection      string            `json:"CollectionType"`
	UserData        struct {
		Played   bool    `json:"Played"`
		Percent  float64 `json:"PlayedPercentage"`
		Unplayed int     `json:"UnplayedItemCount"`
		Position int64   `json:"PlaybackPositionTicks"`
	} `json:"UserData"`
}

type jfList struct {
	Items []jfItem `json:"Items"`
	Total int      `json:"TotalRecordCount"`
}

type jfUser struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Policy struct {
		Admin bool `json:"IsAdministrator"`
	} `json:"Policy"`
}

type jfSession struct {
	UserID     string  `json:"UserId"`
	UserName   string  `json:"UserName"`
	Client     string  `json:"Client"`
	DeviceName string  `json:"DeviceName"`
	Playing    *jfItem `json:"NowPlayingItem"`
	State      struct {
		Position int64 `json:"PositionTicks"`
		Paused   bool  `json:"IsPaused"`
	} `json:"PlayState"`
}

// Card é o que a tela desenha, igual para todas as origens.
type Card struct {
	ID       string     `json:"id,omitempty"` // item no Jellyfin; permite marcar como visto
	Kind     string     `json:"kind"`         // episode | movie | series | album | track
	Title    string     `json:"title"`
	Year     int        `json:"year,omitempty"`
	Season   int        `json:"season"`
	Episode  int        `json:"episode,omitempty"`
	Name     string     `json:"name,omitempty"` // nome do episódio ou do artista
	Poster   string     `json:"poster,omitempty"`
	Link     string     `json:"link,omitempty"`
	OpensIn  string     `json:"opensIn,omitempty"`
	Date     *time.Time `json:"date,omitempty"`
	Progress float64    `json:"progress,omitempty"` // 0–100
	Unseen   int        `json:"unseen,omitempty"`
	New      []EpRef    `json:"new,omitempty"`
	Seen     string     `json:"seen,omitempty"` // no | absent | unknown
	Who      string     `json:"who,omitempty"`
	Where    string     `json:"where,omitempty"`
	Paused   bool       `json:"paused,omitempty"`
	Status   string     `json:"status,omitempty"`
	TimeLeft string     `json:"timeLeft,omitempty"`
	Count    int        `json:"count,omitempty"`
	Released bool       `json:"released,omitempty"`
	Tracks   int        `json:"tracks,omitempty"` // faixas do disco
	Have     int        `json:"have,omitempty"`   // faixas com arquivo
}

type EpRef struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Link    string `json:"link,omitempty"`
}

// Block: Items nulo quer dizer "não consegui ler", nunca "não há nada".
type Block struct {
	Items []Card `json:"items"`
	Total int    `json:"total"`
}

type JellyfinView struct {
	UnseenEpisodes *int   `json:"unseenEpisodes"`
	UnseenMovies   *int   `json:"unseenMovies"`
	Playing        *Block `json:"playing"`
	Resume         *Block `json:"resume"`
	NextUp         *Block `json:"nextUp"`
	Series         *Block `json:"series"`
	Movies         *Block `json:"movies"`
	Recent         *Block `json:"recent"` // usado na linha do tempo sem Sonarr/Radarr
}

const listCap = 300 // o que vai para o navegador; o total verdadeiro acompanha

func jfQuery(user string, kv ...string) url.Values {
	q := url.Values{"userId": {user}, "enableUserData": {"true"}, "imageTypeLimit": {"1"}, "enableImageTypes": {"Primary"}}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return q
}

func (a *app) jfItems(ctx context.Context, s *Session, path string, q url.Values) (jfList, error) {
	return cached(ctx, a.cache, "jf|"+s.UserID+"|"+s.DeviceID+"|"+path+"?"+q.Encode(), func(ctx context.Context) (jfList, error) {
		var l jfList
		err := a.jellyfin.json(ctx, http.MethodGet, path, q, nil, jfAuth(s.DeviceID, s.Token), &l)
		return l, err
	})
}

// me confere a cada consulta (com cache curto) se o token ainda vale e se a
// pessoa ainda é administradora: revogar no Jellyfin vale aqui em segundos.
func (a *app) me(ctx context.Context, s *Session) (jfUser, error) {
	return cached(ctx, a.cache, "me|"+s.UserID+"|"+s.DeviceID, func(ctx context.Context) (jfUser, error) {
		var u jfUser
		err := a.jellyfin.json(ctx, http.MethodGet, "/Users/Me", nil, nil, jfAuth(s.DeviceID, s.Token), &u)
		return u, err
	})
}

func (a *app) allSeries(ctx context.Context, s *Session) (jfList, error) {
	return a.jfItems(ctx, s, "/Items", jfQuery(s.UserID, "includeItemTypes", "Series", "recursive", "true", "fields", "ProviderIds", "sortBy", "SortName"))
}

func (a *app) allMovies(ctx context.Context, s *Session) (jfList, error) {
	return a.jfItems(ctx, s, "/Items", jfQuery(s.UserID, "includeItemTypes", "Movie", "recursive", "true",
		"fields", "ProviderIds,DateCreated", "sortBy", "DateCreated", "sortOrder", "Descending", "collapseBoxSetItems", "false"))
}

func (a *app) jfLink(id string) string {
	return a.cfg.Jellyfin.PublicURL + "/web/#/details?id=" + url.QueryEscape(id)
}

func jfPoster(id, tag string) string {
	if id == "" || tag == "" {
		return ""
	}
	return "/img/jellyfin/" + id + "?v=" + url.QueryEscape(tag)
}

func (a *app) jfCard(it jfItem) Card {
	c := Card{ID: it.ID, Title: it.Name, Year: it.Year, Link: a.jfLink(it.ID), OpensIn: "jellyfin", Progress: it.UserData.Percent}
	switch it.Type {
	case "Episode":
		c.Kind, c.Title, c.Name = "episode", it.SeriesName, it.Name
		c.Season, c.Episode, c.Year = it.Season, it.Episode, 0
		c.Poster = jfPoster(it.SeriesID, it.SeriesPosterTag)
	case "Series":
		c.Kind, c.Unseen = "series", it.UserData.Unplayed
		c.Poster = jfPoster(it.ID, it.ImageTags["Primary"])
	case "MusicAlbum", "Audio":
		c.Kind, c.Name, c.Progress = "album", it.AlbumArtist, 0
		if it.Type == "Audio" {
			c.Kind = "track"
		}
		c.Poster = jfPoster(it.ID, it.ImageTags["Primary"])
	default:
		c.Kind = "movie"
		c.Poster = jfPoster(it.ID, it.ImageTags["Primary"])
	}
	if !it.Created.IsZero() {
		t := it.Created
		c.Date = &t
	}
	return c
}

func (a *app) jellyfinView(ctx context.Context, s *Session) (*JellyfinView, error) {
	me, err := a.me(ctx, s)
	if err != nil {
		return nil, err
	}
	v := &JellyfinView{}
	cutoff := time.Now().AddDate(0, 0, -a.cfg.ArrivalDays)
	var recent, series jfList
	var recentErr, seriesErr error
	var wg sync.WaitGroup
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	block := func(dst **Block, path string, q url.Values) func() {
		return func() {
			l, err := a.jfItems(ctx, s, path, q)
			if err != nil {
				return
			}
			b := &Block{Items: []Card{}, Total: l.Total}
			for _, it := range l.Items {
				if it.Type == "Episode" || it.Type == "Movie" {
					b.Items = append(b.Items, a.jfCard(it))
				}
			}
			*dst = b
		}
	}
	run(block(&v.Resume, "/UserItems/Resume", jfQuery(s.UserID, "mediaTypes", "Video", "limit", "30")))
	run(block(&v.NextUp, "/Shows/NextUp", jfQuery(s.UserID, "limit", "30", "enableResumable", "false")))
	run(func() {
		recent, recentErr = a.jfItems(ctx, s, "/Items", jfQuery(s.UserID, "includeItemTypes", "Episode", "recursive", "true",
			"isPlayed", "false", "isMissing", "false", "fields", "DateCreated", "sortBy", "DateCreated", "sortOrder", "Descending", "limit", "300"))
	})
	run(func() { series, seriesErr = a.allSeries(ctx, s) })
	run(func() {
		l, err := a.allMovies(ctx, s)
		if err != nil {
			return
		}
		b := &Block{Items: []Card{}}
		for _, it := range l.Items {
			if it.UserData.Played {
				continue
			}
			b.Total++
			if len(b.Items) < listCap {
				b.Items = append(b.Items, a.jfCard(it))
			}
		}
		n := b.Total
		v.Movies, v.UnseenMovies = b, &n
	})
	run(func() { v.Playing = a.playing(ctx, s, me) })
	wg.Wait()

	if recentErr == nil {
		n := recent.Total
		v.UnseenEpisodes = &n
	}
	if seriesErr == nil && recentErr == nil {
		news := map[string][]EpRef{}
		last := map[string]time.Time{}
		for _, e := range recent.Items { // do mais novo para o mais antigo
			if e.Created.Before(cutoff) {
				continue
			}
			if _, ok := last[e.SeriesID]; !ok {
				last[e.SeriesID] = e.Created
			}
			news[e.SeriesID] = append(news[e.SeriesID], EpRef{e.Season, e.Episode, a.jfLink(e.ID)})
		}
		b := &Block{Items: []Card{}}
		for _, it := range series.Items {
			if it.UserData.Unplayed == 0 {
				continue
			}
			c := a.jfCard(it)
			c.New = news[it.ID]
			sort.Slice(c.New, func(i, j int) bool {
				return c.New[i].Season*10000+c.New[i].Episode < c.New[j].Season*10000+c.New[j].Episode
			})
			if t, ok := last[it.ID]; ok {
				c.Date = &t
			}
			b.Items = append(b.Items, c)
		}
		b.Total = len(b.Items)
		sort.SliceStable(b.Items, func(i, j int) bool { // com novidade primeiro
			x, y := b.Items[i].Date, b.Items[j].Date
			return x != nil && (y == nil || x.After(*y))
		})
		if len(b.Items) > listCap {
			b.Items = b.Items[:listCap]
		}
		v.Series = b
	}
	if recentErr == nil && v.Movies != nil {
		b := &Block{Items: []Card{}}
		for _, e := range recent.Items {
			if e.Created.After(cutoff) {
				b.Items = append(b.Items, a.jfCard(e))
			}
		}
		for _, m := range v.Movies.Items {
			if m.Date != nil && m.Date.After(cutoff) {
				b.Items = append(b.Items, m)
			}
		}
		for i := range b.Items {
			b.Items[i].Seen = "no"
		}
		b.Total = len(b.Items)
		v.Recent = b
	}
	if v.Resume == nil && v.NextUp == nil && v.Series == nil && v.Movies == nil {
		return nil, errUnreachable
	}
	return v, nil
}

func (a *app) playing(ctx context.Context, s *Session, me jfUser) *Block {
	list, err := cached(ctx, a.cache, "sessions|"+s.UserID+"|"+s.DeviceID, func(ctx context.Context) ([]jfSession, error) {
		var l []jfSession
		err := a.jellyfin.json(ctx, http.MethodGet, "/Sessions", url.Values{"activeWithinSeconds": {"300"}}, nil, jfAuth(s.DeviceID, s.Token), &l)
		return l, err
	})
	if err != nil {
		return nil
	}
	b := &Block{Items: []Card{}}
	for _, p := range list {
		if p.Playing == nil || (p.Playing.Type != "Episode" && p.Playing.Type != "Movie") {
			continue
		}
		mine := p.UserID == s.UserID
		if !mine && !me.Policy.Admin { // o que os outros assistem é só para administrador
			continue
		}
		c := a.jfCard(*p.Playing)
		c.Date, c.Paused, c.Where = nil, p.State.Paused, p.DeviceName
		if !mine {
			c.Who = p.UserName
		}
		if p.Playing.RunTimeTicks > 0 {
			c.Progress = float64(p.State.Position) * 100 / float64(p.Playing.RunTimeTicks)
		}
		b.Items = append(b.Items, c)
	}
	b.Total = len(b.Items)
	return b
}

// library responde "a pessoa já viu isto?" cruzando por ID, nunca por título.
// O mesmo título pode existir em mais de uma biblioteca: guarda todas as cópias.
type library struct {
	ids map[string][]jfItem // "tvdb:123" → itens
}

func newLibrary(l jfList) library {
	lib := library{ids: make(map[string][]jfItem, len(l.Items)*2)}
	for _, it := range l.Items {
		for k, v := range it.Providers {
			k = strings.ToLower(k)
			if (k == "tvdb" || k == "tmdb" || k == "imdb") && v != "" {
				k += ":" + strings.ToLower(v)
				lib.ids[k] = append(lib.ids[k], it)
			}
		}
	}
	return lib
}

func (l library) find(tvdb, tmdb int, imdb string) (found []jfItem) {
	seen := map[string]bool{}
	for _, k := range idKeys(tvdb, tmdb, imdb) {
		for _, it := range l.ids[k] {
			if !seen[it.ID] {
				seen[it.ID] = true
				found = append(found, it)
			}
		}
	}
	return
}

// bestCopy escolhe entre cópias do mesmo título: ter visto uma vale por todas;
// depois, a que já foi começada.
func bestCopy(items []jfItem) (best jfItem, ok bool) {
	for i, it := range items {
		if i == 0 || (it.UserData.Played && !best.UserData.Played) ||
			(it.UserData.Played == best.UserData.Played && it.UserData.Percent > best.UserData.Percent) {
			best = it
		}
	}
	return best, len(items) > 0
}

func idKeys(tvdb, tmdb int, imdb string) (keys []string) {
	if tvdb > 0 {
		keys = append(keys, "tvdb:"+strconv.Itoa(tvdb))
	}
	if tmdb > 0 {
		keys = append(keys, "tmdb:"+strconv.Itoa(tmdb))
	}
	if imdb != "" {
		keys = append(keys, "imdb:"+strings.ToLower(imdb))
	}
	return
}
