package main

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
)

// Música que já está no Jellyfin. "Por ouvir" é a conta da própria pessoa no
// Jellyfin: disco sem nenhuma faixa tocada. Quem ouve por outro programa não deixa
// marca ali; a tela avisa isso, e o botão "Já ouvi" resolve.
type MusicView struct {
	Library       bool   `json:"library"` // a pessoa tem biblioteca de música
	Added         *Block `json:"added"`   // últimas adicionadas, ouvidas ou não
	Unheard       *Block `json:"unheard"`
	UnheardAlbums *int   `json:"unheardAlbums"`
	UnheardTracks *int   `json:"unheardTracks"` // faixas soltas, sem disco
}

const (
	heardPag = 2000 // faixas por leitura: a lista inteira de uma vez não caberia na memória
)

func (a *app) allAlbums(ctx context.Context, s *Session) (jfList, error) {
	return a.jfItems(ctx, s, "/Items", url.Values{"userId": {s.UserID}, "includeItemTypes": {"MusicAlbum"}, "recursive": {"true"},
		"fields": {"ProviderIds,DateCreated"}, "enableUserData": {"false"}, "imageTypeLimit": {"1"}, "enableImageTypes": {"Primary"},
		"sortBy": {"DateCreated,SortName"}, "sortOrder": {"Descending"}})
}

// pages lê faixas aos poucos e entrega uma a uma.
func (a *app) pages(ctx context.Context, s *Session, q url.Values, each func(jfItem)) error {
	q.Set("userId", s.UserID)
	q.Set("includeItemTypes", "Audio")
	q.Set("limit", strconv.Itoa(heardPag))
	for start := 0; ; start += heardPag {
		q.Set("startIndex", strconv.Itoa(start))
		var l jfList
		if err := a.jellyfin.json(ctx, http.MethodGet, "/Items", q, nil, jfAuth(s.DeviceID, s.Token), &l); err != nil {
			return err
		}
		for _, it := range l.Items {
			each(it)
		}
		if len(l.Items) < heardPag {
			return nil
		}
	}
}

// heardAlbums: discos em que a pessoa já tocou ao menos uma faixa. O Jellyfin não
// traz essa conta pronta no disco.
func (a *app) heardAlbums(ctx context.Context, s *Session) (map[string]bool, error) {
	return cached(ctx, a.cache, "jf|"+s.UserID+"|"+s.DeviceID+"|heard", func(ctx context.Context) (map[string]bool, error) {
		out := map[string]bool{}
		err := a.pages(ctx, s, url.Values{"recursive": {"true"}, "isPlayed": {"true"}, "enableUserData": {"false"}, "enableImages": {"false"}, "sortBy": {"SortName"}},
			func(it jfItem) {
				if it.AlbumID != "" {
					out[it.AlbumID] = true
				}
			})
		return out, err
	})
}

// looseTracks: faixa solta é a que está direto na raiz da biblioteca; numa pasta, o
// Jellyfin já faz um disco. Perguntar por biblioteca deixa de fora as aberturas de série.
func (a *app) looseTracks(ctx context.Context, s *Session, lib string) ([]Card, error) {
	return cached(ctx, a.cache, "jf|"+s.UserID+"|"+s.DeviceID+"|loose|"+lib, func(ctx context.Context) ([]Card, error) {
		var out []Card
		err := a.pages(ctx, s, url.Values{"parentId": {lib}, "fields": {"DateCreated"}, "enableUserData": {"true"}, "imageTypeLimit": {"1"},
			"enableImageTypes": {"Primary"}, "sortBy": {"DateCreated,SortName"}, "sortOrder": {"Descending"}},
			func(it jfItem) {
				if it.Type == "Audio" && it.AlbumID == "" {
					c := a.jfCard(it)
					if !it.UserData.Played {
						c.Seen = "no"
					}
					out = append(out, c)
				}
			})
		return out, err
	})
}

func (a *app) musicView(ctx context.Context, s *Session) (*MusicView, error) {
	views, err := a.jfItems(ctx, s, "/UserViews", url.Values{"userId": {s.UserID}})
	if err != nil {
		return nil, err
	}
	v := &MusicView{}
	added, unheard := &Block{Items: []Card{}}, &Block{Items: []Card{}}
	nAlbums, nTracks := 0, 0
	heard := map[string]bool{}
	for _, lib := range views.Items {
		if lib.Collection != "music" {
			continue
		}
		if !v.Library { // uma vez, para todas as bibliotecas de música
			v.Library = true
			if heard, err = a.heardAlbums(ctx, s); err != nil {
				return nil, err
			}
		}
		loose, err := a.looseTracks(ctx, s, lib.ID)
		if err != nil {
			return nil, err
		}
		added.Total += len(loose)
		added.Items = append(added.Items, loose...)
		for _, c := range loose {
			if c.Seen == "no" {
				nTracks++
				unheard.Items = append(unheard.Items, c)
			}
		}
	}
	if !v.Library {
		return v, nil
	}
	albums, err := a.allAlbums(ctx, s)
	if err != nil {
		return nil, err
	}
	for i, it := range albums.Items { // do mais novo para o mais antigo
		c := a.jfCard(it)
		if !heard[it.ID] {
			c.Seen = "no"
			nAlbums++
			if nAlbums <= listCap {
				unheard.Items = append(unheard.Items, c)
			}
		}
		if i < listCap {
			added.Items = append(added.Items, c)
		}
	}
	added.Total += len(albums.Items)
	unheard.Total = nAlbums + nTracks
	newest(added, listCap)
	newest(unheard, listCap)
	v.Added, v.Unheard, v.UnheardAlbums, v.UnheardTracks = added, unheard, &nAlbums, &nTracks
	return v, nil
}

func newest(b *Block, limit int) {
	sort.SliceStable(b.Items, func(i, j int) bool {
		x, y := b.Items[i].Date, b.Items[j].Date
		return x != nil && (y == nil || x.After(*y))
	})
	if len(b.Items) > limit {
		b.Items = b.Items[:limit]
	}
}
