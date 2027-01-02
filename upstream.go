package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

const maxBody = 48 << 20

var (
	errAuth        = errors.New("não autorizado")
	errUnreachable = errors.New("sem resposta")
	errForbidden   = errors.New("caminho fora da lista permitida")
)

// statusError é uma resposta inesperada da origem.
type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

// As chaves do Sonarr, do Radarr e do Lidarr dão acesso total a eles. Por isso o servidor
// só sabe fazer GET, e só destes caminhos: qualquer outro é recusado aqui.
var (
	arrAllowed    = regexp.MustCompile(`^/api/v3/(series|movie|queue|calendar|wanted/missing|history/since|mediacover/[0-9]{1,9}/poster-(250|500)\.jpg)$`)
	lidarrAllowed = regexp.MustCompile(`^/api/v1/(album|queue|calendar|wanted/missing|history/since|mediacover/album/[0-9]{1,9}/cover-500\.jpg)$`)
	jfAllowed     = regexp.MustCompile(`^/(Users/Me|UserViews|Items|UserItems/Resume|Shows/NextUp|Shows/[0-9a-f]{32}/Episodes|Sessions|System/Info/Public|QuickConnect/(Enabled|Connect)|Items/[0-9a-f]{32}/Images/(Primary|Thumb|Backdrop))$`)
	jfPosts       = regexp.MustCompile(`^/(Users/AuthenticateByName|Users/AuthenticateWithQuickConnect|QuickConnect/Initiate|Sessions/Logout|UserPlayedItems/[0-9a-f]{32}|UserItems/[0-9a-f]{32}/UserData)$`)
	jfDeletes     = regexp.MustCompile(`^/UserPlayedItems/[0-9a-f]{32}$`)
)

type upstream struct {
	src    Source
	client *http.Client
	isArr  bool
}

func newUpstream(src Source, isArr bool) *upstream {
	return &upstream{src: src, isArr: isArr, client: &http.Client{
		Timeout: 20 * time.Second,
		// Seguir redirecionamento poderia levar a chave para outro servidor.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// gets devolve a lista do que se pode ler nesta origem.
func (u *upstream) gets() *regexp.Regexp {
	switch {
	case !u.isArr:
		return jfAllowed
	case u.src.Name == "Lidarr":
		return lidarrAllowed
	}
	return arrAllowed
}

// jfAuth monta o cabeçalho de identificação que o Jellyfin exige.
func jfAuth(deviceID, token string) string {
	h := fmt.Sprintf(`MediaBrowser Client="%s", Device="Web", DeviceId="%s", Version="%s"`, appName, deviceID, version)
	if token != "" {
		h += fmt.Sprintf(`, Token="%s"`, token)
	}
	return h
}

func (u *upstream) do(ctx context.Context, method, path string, q url.Values, body any, auth string) (*http.Response, error) {
	allowed := method == http.MethodGet && u.gets().MatchString(path)
	if method == http.MethodPost && !u.isArr && jfPosts.MatchString(path) {
		allowed = true
	}
	if method == http.MethodDelete && !u.isArr && jfDeletes.MatchString(path) {
		allowed = true
	}
	if !allowed {
		return nil, errForbidden
	}
	target := u.src.URL + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, errUnreachable
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if u.isArr {
		key, err := u.src.Key.Get()
		if err != nil {
			return nil, err
		}
		req.Header.Set("X-Api-Key", key)
	} else {
		req.Header.Set("Authorization", auth)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		// O erro original traz a URL interna; fica fora da resposta e do log.
		return nil, errUnreachable
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, errAuth
	}
	return nil, statusError{resp.StatusCode}
}

func (u *upstream) json(ctx context.Context, method, path string, q url.Values, body any, auth string, out any) error {
	resp, err := u.do(ctx, method, path, q, body, auth)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("resposta ilegível")
	}
	return nil
}

// cache guarda resultados já reduzidos aos campos usados e junta pedidos
// simultâneos iguais numa chamada só. Erro não fica guardado.
type cache struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[string]*entry
}

type entry struct {
	done chan struct{}
	at   time.Time
	val  any
	err  error
}

func newCache(ttl time.Duration) *cache { return &cache{ttl: ttl, m: map[string]*entry{}} }

func cached[T any](ctx context.Context, c *cache, key string, load func(context.Context) (T, error)) (T, error) {
	c.mu.Lock()
	e, ok := c.m[key]
	if ok {
		select {
		case <-e.done:
			ok = e.err == nil && time.Since(e.at) < c.ttl
		default: // em andamento: espera o mesmo resultado
		}
	}
	if !ok {
		for k, old := range c.m {
			select {
			case <-old.done:
				if time.Since(old.at) >= c.ttl {
					delete(c.m, k)
				}
			default:
			}
		}
		e = &entry{done: make(chan struct{})}
		c.m[key] = e
		c.mu.Unlock()
		// Não usa o contexto do pedido: se quem abriu fechar a aba, os outros
		// que esperam o mesmo resultado não podem falhar por isso.
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
		func() {
			defer cancel()
			defer func() {
				if r := recover(); r != nil {
					e.err = fmt.Errorf("falha interna")
				}
				e.at = time.Now()
				close(e.done)
			}()
			e.val, e.err = load(bg)
		}()
	} else {
		c.mu.Unlock()
	}
	var zero T
	select {
	case <-e.done:
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	if e.err != nil {
		return zero, e.err
	}
	return e.val.(T), nil
}
