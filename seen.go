package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Única escrita do painel: marcar como visto ou ouvido (e desfazer), sempre com o token da
// própria pessoa. O Jellyfin confere as permissões; aqui só passam IDs bem formados.

const seenMax = 1000 // episódios ou faixas por pedido

// SeenItem guarda o que o Desfazer precisa: marcar como visto zera o ponto em que
// a pessoa parou, e só quem tinha a posição pode devolvê-la.
type SeenItem struct {
	ID    string `json:"id"`
	Ticks int64  `json:"ticks,omitempty"`
}

type seenResult struct {
	Items  []SeenItem `json:"items"`
	Failed int        `json:"failed"`
}

func (a *app) handleSeen(w http.ResponseWriter, r *http.Request, s *Session) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.IDs) == 0 || len(in.IDs) > 100 {
		writeJSON(w, 400, map[string]string{"error": "invalid"})
		return
	}
	for _, id := range in.IDs {
		if !hexID.MatchString(id) {
			writeJSON(w, 400, map[string]string{"error": "invalid"})
			return
		}
	}
	todo, err := a.unseenOf(r.Context(), s, in.IDs)
	if err == nil && len(todo) > seenMax {
		writeJSON(w, 400, map[string]string{"error": "toomany"})
		return
	}
	if err != nil {
		a.reply(w, r, a.cfg.Jellyfin, nil, err)
		return
	}
	a.applySeen(w, r, s, todo, func(ctx context.Context, it SeenItem) error {
		return a.jellyfin.json(ctx, http.MethodPost, "/UserPlayedItems/"+it.ID, url.Values{"userId": {s.UserID}}, nil, jfAuth(s.DeviceID, s.Token), nil)
	})
}

func (a *app) handleUnseen(w http.ResponseWriter, r *http.Request, s *Session) {
	var in struct {
		Items []SeenItem `json:"items"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Items) == 0 || len(in.Items) > seenMax {
		writeJSON(w, 400, map[string]string{"error": "invalid"})
		return
	}
	for _, it := range in.Items {
		if !hexID.MatchString(it.ID) || it.Ticks < 0 {
			writeJSON(w, 400, map[string]string{"error": "invalid"})
			return
		}
	}
	a.applySeen(w, r, s, in.Items, func(ctx context.Context, it SeenItem) error {
		q, auth := url.Values{"userId": {s.UserID}}, jfAuth(s.DeviceID, s.Token)
		if err := a.jellyfin.json(ctx, http.MethodDelete, "/UserPlayedItems/"+it.ID, q, nil, auth, nil); err != nil || it.Ticks == 0 {
			return err
		}
		return a.jellyfin.json(ctx, http.MethodPost, "/UserItems/"+it.ID+"/UserData", q,
			map[string]any{"PlaybackPositionTicks": it.Ticks, "Played": false}, auth, nil)
	})
}

// unseenOf troca cada série pelos episódios e cada disco pelas faixas que faltam. Marcar a série de uma
// vez seria mais simples, mas o Desfazer apagaria também o que já estava visto.
// Lê direto, sem cache: decide o que vai ser alterado.
func (a *app) unseenOf(ctx context.Context, s *Session, ids []string) ([]SeenItem, error) {
	read := func(path string, q url.Values) (l jfList, err error) {
		err = a.jellyfin.json(ctx, http.MethodGet, path, q, nil, jfAuth(s.DeviceID, s.Token), &l)
		return
	}
	l, err := read("/Items", url.Values{"userId": {s.UserID}, "ids": {strings.Join(ids, ",")}, "enableUserData": {"true"}, "enableImages": {"false"}})
	if err != nil {
		return nil, err
	}
	out, seen := []SeenItem{}, map[string]bool{}
	add := func(it jfItem) {
		if (it.Type == "Episode" || it.Type == "Movie" || it.Type == "Audio") && !it.UserData.Played && hexID.MatchString(it.ID) && !seen[it.ID] {
			seen[it.ID] = true
			out = append(out, SeenItem{it.ID, it.UserData.Position})
		}
	}
	for _, it := range l.Items {
		if it.Type != "Series" && it.Type != "MusicAlbum" {
			add(it)
			continue
		}
		if !hexID.MatchString(it.ID) {
			continue
		}
		path, q := "/Shows/"+it.ID+"/Episodes", url.Values{"userId": {s.UserID}, "enableUserData": {"true"}, "enableImages": {"false"}, "isMissing": {"false"}}
		if it.Type == "MusicAlbum" {
			path, q = "/Items", url.Values{"userId": {s.UserID}, "albumIds": {it.ID}, "includeItemTypes": {"Audio"}, "recursive": {"true"},
				"enableUserData": {"true"}, "enableImages": {"false"}}
		}
		eps, err := read(path, q)
		if err != nil {
			return nil, err
		}
		for _, e := range eps.Items {
			add(e)
		}
	}
	return out, nil
}

func (a *app) applySeen(w http.ResponseWriter, r *http.Request, s *Session, items []SeenItem, f func(context.Context, SeenItem) error) {
	// Fechar a aba no meio não pode deixar uma série pela metade.
	ctx := context.WithoutCancel(r.Context())
	res := seenResult{Items: []SeenItem{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var last error
	sem := make(chan struct{}, 4)
	for _, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			err := f(ctx, it)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				res.Failed++
				last = err
				return
			}
			res.Items = append(res.Items, it)
		}()
	}
	wg.Wait()
	a.cache.drop("jf|" + s.UserID + "|")
	if len(res.Items) == 0 && last != nil {
		if errors.Is(last, errAuth) { // a leitura acabou de funcionar: falta permissão, não login
			last = statusError{403}
		}
		a.reply(w, r, a.cfg.Jellyfin, nil, last)
		return
	}
	if last != nil {
		slog.Warn("marcação incompleta", "ok", len(res.Items), "falhas", res.Failed)
	}
	writeJSON(w, 200, res)
}

// drop esquece o que começa com prefix, inclusive leitura em andamento: ela pode
// ter começado antes da mudança.
func (c *cache) drop(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if strings.HasPrefix(k, prefix) {
			delete(c.m, k)
		}
	}
}
