// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ivandrailvom Evânio Dias

// Um servidor só, com a interface embutida, que mostra a cada pessoa o que
// chegou e ela ainda não assistiu nem ouviu. Jellyfin diz o que foi visto e
// ouvido; Sonarr, Radarr e Lidarr dizem o que chegou, o que está baixando e o que
// falta. Dos três só lê. No Jellyfin grava uma coisa, a pedido da pessoa: visto ou
// ouvido, e o contrário.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const appName = "por-assistir-e-ouvir"

var version = "dev" // preenchida na compilação com -ldflags

//go:embed web
var webFS embed.FS

type app struct {
	cfg      *Config
	jellyfin *upstream
	sonarr   *upstream
	radarr   *upstream
	lidarr   *upstream
	cache    *cache
	seal     *sealer
	logins   *limiter
}

func newApp(cfg *Config) (*app, error) {
	secret, _ := cfg.SessionKey.Get()
	seal, err := newSealer(secret, cfg.CookieSecure)
	if err != nil {
		return nil, err
	}
	return &app{
		cfg: cfg, seal: seal, cache: newCache(cfg.CacheTTL),
		jellyfin: newUpstream(cfg.Jellyfin, false),
		sonarr:   newUpstream(cfg.Sonarr, true),
		radarr:   newUpstream(cfg.Radarr, true),
		lidarr:   newUpstream(cfg.Lidarr, true),
		logins:   &limiter{max: 5, window: 5 * time.Minute, hits: map[string][]time.Time{}},
	}, nil
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "version": version})
	})
	mux.HandleFunc("GET /api/config", a.handleConfig)
	mux.HandleFunc("POST /api/login", a.handleLogin)
	mux.HandleFunc("POST /api/quickconnect", a.handleQuickStart)
	mux.HandleFunc("POST /api/quickconnect/check", a.handleQuickCheck)
	mux.HandleFunc("POST /api/logout", a.handleLogout)
	mux.HandleFunc("GET /api/me", a.authed(func(w http.ResponseWriter, r *http.Request, s *Session) {
		me, err := a.me(r.Context(), s)
		a.reply(w, r, a.cfg.Jellyfin, map[string]any{"name": me.Name, "admin": me.Policy.Admin}, err)
	}))
	mux.HandleFunc("GET /api/jellyfin", a.authed(func(w http.ResponseWriter, r *http.Request, s *Session) {
		v, err := a.jellyfinView(r.Context(), s)
		a.reply(w, r, a.cfg.Jellyfin, v, err)
	}))
	mux.HandleFunc("GET /api/sonarr", a.authed(func(w http.ResponseWriter, r *http.Request, s *Session) {
		if !a.cfg.Sonarr.Enabled() {
			writeJSON(w, 404, map[string]string{"error": "disabled"})
			return
		}
		v, err := a.sonarrView(r.Context(), s)
		a.reply(w, r, a.cfg.Sonarr, v, err)
	}))
	mux.HandleFunc("GET /api/radarr", a.authed(func(w http.ResponseWriter, r *http.Request, s *Session) {
		if !a.cfg.Radarr.Enabled() {
			writeJSON(w, 404, map[string]string{"error": "disabled"})
			return
		}
		v, err := a.radarrView(r.Context(), s)
		a.reply(w, r, a.cfg.Radarr, v, err)
	}))
	mux.HandleFunc("GET /api/lidarr", a.authed(a.handleLidarr))
	mux.HandleFunc("GET /api/music", a.authed(func(w http.ResponseWriter, r *http.Request, s *Session) {
		v, err := a.musicView(r.Context(), s)
		a.reply(w, r, a.cfg.Jellyfin, v, err)
	}))
	mux.HandleFunc("POST /api/seen", a.authed(a.handleSeen))
	mux.HandleFunc("POST /api/unseen", a.authed(a.handleUnseen))
	mux.HandleFunc("GET /img/{source}/{id}", a.authed(a.handleImage))
	static, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(static)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Cache-Control", "public, max-age=2592000")
		}
		files.ServeHTTP(w, r)
	})
	return a.protect(mux)
}

// protect: cabeçalhos de segurança, bloqueio de pedido vindo de outro site e log.
func (a *app) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodPost {
			ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			site := r.Header.Get("Sec-Fetch-Site")
			if ct != "application/json" || (site != "" && site != "same-origin") {
				writeJSON(w, 403, map[string]string{"error": "forbidden"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		}
		rec := &recorder{ResponseWriter: w, code: 200}
		start := time.Now()
		next.ServeHTTP(rec, r)
		if r.URL.Path != "/healthz" {
			// Só método, rota, código e tempo: nada de consulta, corpo ou usuário.
			slog.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.code, "ms", time.Since(start).Milliseconds())
		}
	})
}

type recorder struct {
	http.ResponseWriter
	code int
}

func (r *recorder) WriteHeader(c int) { r.code = c; r.ResponseWriter.WriteHeader(c) }

func (a *app) authed(h func(http.ResponseWriter, *http.Request, *Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := a.seal.session(r)
		if !ok {
			writeJSON(w, 401, map[string]string{"error": "login"})
			return
		}
		h(w, r, s)
	}
}

// reply traduz a falha de uma origem num código que a tela sabe explicar.
func (a *app) reply(w http.ResponseWriter, _ *http.Request, src Source, v any, err error) {
	if err == nil {
		writeJSON(w, 200, v)
		return
	}
	var st statusError
	switch {
	case errors.Is(err, errAuth) && src.Name == a.cfg.Jellyfin.Name:
		a.seal.clear(w, sessionCookie)
		writeJSON(w, 401, map[string]string{"error": "login"})
		return
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, errAuth):
		writeJSON(w, 502, map[string]string{"error": "key"})
	case errors.As(err, &st):
		writeJSON(w, 502, map[string]any{"error": "status", "code": st.code})
	default:
		writeJSON(w, 502, map[string]string{"error": "unreachable"})
	}
	slog.Warn("origem com falha", "source", src.Name, "err", err.Error())
}

func (a *app) handleConfig(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"version": version, "problems": a.cfg.Problems, "ready": a.cfg.Jellyfin.Enabled(),
		"sonarr": a.cfg.Sonarr.Enabled(), "radarr": a.cfg.Radarr.Enabled(), "lidarr": a.cfg.Lidarr.Enabled(), "arrivalDays": a.cfg.ArrivalDays}
	if a.cfg.Jellyfin.Enabled() {
		quick, err := cached(r.Context(), a.cache, "quick", func(ctx context.Context) (bool, error) {
			var b bool
			err := a.jellyfin.json(ctx, http.MethodGet, "/QuickConnect/Enabled", nil, nil, jfAuth("setup", ""), &b)
			return b, err
		})
		out["quickConnect"], out["jellyfinUp"] = quick, err == nil
	}
	writeJSON(w, 200, out)
}

type jfAuthResult struct {
	Token string `json:"AccessToken"`
	User  jfUser `json:"User"`
}

var hexID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (a *app) startSession(w http.ResponseWriter, res jfAuthResult, deviceID string) bool {
	id := strings.ToLower(strings.ReplaceAll(res.User.ID, "-", ""))
	if res.Token == "" || strings.ContainsAny(res.Token, "\"\r\n") || !hexID.MatchString(id) {
		writeJSON(w, 502, map[string]string{"error": "unreachable"})
		return false
	}
	s := Session{Token: res.Token, DeviceID: deviceID, UserID: id, Admin: res.User.Policy.Admin, Expires: time.Now().Add(a.cfg.SessionTTL)}
	if a.seal.set(w, sessionCookie, s, a.cfg.SessionTTL) != nil {
		writeJSON(w, 500, map[string]string{"error": "internal"})
		return false
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
	return true
}

func (a *app) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Username == "" {
		writeJSON(w, 400, map[string]string{"error": "credentials"})
		return
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	key := host + "|" + strings.ToLower(in.Username)
	if a.logins.blocked(key) {
		writeJSON(w, 429, map[string]string{"error": "wait"})
		return
	}
	device := randomID()
	var res jfAuthResult
	err := a.jellyfin.json(r.Context(), http.MethodPost, "/Users/AuthenticateByName", nil,
		map[string]string{"Username": in.Username, "Pw": in.Password}, jfAuth(device, ""), &res)
	if errors.Is(err, errAuth) {
		a.logins.fail(key)
		slog.Warn("login recusado", "remote", host)
		writeJSON(w, 403, map[string]string{"error": "credentials"})
		return
	}
	if err != nil {
		a.reply(w, r, a.cfg.Jellyfin, nil, err)
		return
	}
	a.startSession(w, res, device)
}

func (a *app) handleQuickStart(w http.ResponseWriter, r *http.Request) {
	device := randomID()
	var res struct{ Secret, Code string }
	if err := a.jellyfin.json(r.Context(), http.MethodPost, "/QuickConnect/Initiate", nil, nil, jfAuth(device, ""), &res); err != nil {
		slog.Warn("quick connect indisponível", "err", err.Error())
		writeJSON(w, 502, map[string]string{"error": "unreachable"})
		return
	}
	const ttl = 10 * time.Minute
	if a.seal.set(w, quickCookie, quickConnect{res.Secret, device, time.Now().Add(ttl)}, ttl) != nil {
		writeJSON(w, 500, map[string]string{"error": "internal"})
		return
	}
	writeJSON(w, 200, map[string]string{"code": res.Code})
}

func (a *app) handleQuickCheck(w http.ResponseWriter, r *http.Request) {
	var qc quickConnect
	c, err := r.Cookie(quickCookie)
	if err != nil || a.seal.open(quickCookie, c.Value, &qc) != nil || time.Now().After(qc.Expires) {
		writeJSON(w, 410, map[string]string{"error": "expired"})
		return
	}
	var st struct{ Authenticated bool }
	err = a.jellyfin.json(r.Context(), http.MethodGet, "/QuickConnect/Connect", url.Values{"secret": {qc.Secret}}, nil, jfAuth(qc.DeviceID, ""), &st)
	var se statusError
	if errors.As(err, &se) && se.code == 404 {
		writeJSON(w, 410, map[string]string{"error": "expired"})
		return
	}
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "unreachable"})
		return
	}
	if !st.Authenticated {
		writeJSON(w, 200, map[string]string{"status": "waiting"})
		return
	}
	var res jfAuthResult
	if err := a.jellyfin.json(r.Context(), http.MethodPost, "/Users/AuthenticateWithQuickConnect", nil,
		map[string]string{"Secret": qc.Secret}, jfAuth(qc.DeviceID, ""), &res); err != nil {
		writeJSON(w, 502, map[string]string{"error": "unreachable"})
		return
	}
	a.seal.clear(w, quickCookie)
	a.startSession(w, res, qc.DeviceID)
}

func (a *app) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s, ok := a.seal.session(r); ok { // revoga também no Jellyfin
		_ = a.jellyfin.json(r.Context(), http.MethodPost, "/Sessions/Logout", nil, nil, jfAuth(s.DeviceID, s.Token), nil)
	}
	a.seal.clear(w, sessionCookie)
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

var numID = regexp.MustCompile(`^[0-9]{1,9}$`)

// handleImage só aceita origem conhecida e ID bem formado; o endereço é montado
// aqui, então não há como pedir uma URL qualquer.
func (a *app) handleImage(w http.ResponseWriter, r *http.Request, s *Session) {
	id := r.PathValue("id")
	var resp *http.Response
	var err error
	switch src := r.PathValue("source"); {
	case src == "jellyfin" && hexID.MatchString(id):
		resp, err = a.jellyfin.do(r.Context(), http.MethodGet, "/Items/"+id+"/Images/Primary",
			url.Values{"maxWidth": {"400"}, "quality": {"88"}}, nil, jfAuth(s.DeviceID, s.Token))
	case src == "sonarr" && a.cfg.Sonarr.Enabled() && numID.MatchString(id):
		if !a.maySeePoster(r.Context(), s, src, id) {
			http.NotFound(w, r)
			return
		}
		resp, err = a.sonarr.do(r.Context(), http.MethodGet, "/api/v3/mediacover/"+id+"/poster-500.jpg", nil, nil, "")
	case src == "radarr" && a.cfg.Radarr.Enabled() && numID.MatchString(id):
		if !a.maySeePoster(r.Context(), s, src, id) {
			http.NotFound(w, r)
			return
		}
		resp, err = a.radarr.do(r.Context(), http.MethodGet, "/api/v3/mediacover/"+id+"/poster-500.jpg", nil, nil, "")
	case src == "lidarr" && a.cfg.Lidarr.Enabled() && numID.MatchString(id):
		if !a.maySeePoster(r.Context(), s, src, id) {
			http.NotFound(w, r)
			return
		}
		resp, err = a.lidarr.do(r.Context(), http.MethodGet, "/api/v1/mediacover/album/"+id+"/cover-500.jpg", nil, nil, "")
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer resp.Body.Close()
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch ct {
	case "image/jpeg", "image/png", "image/webp", "image/avif", "image/gif":
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 8<<20))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg := loadConfig()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			println(version)
			return
		case "healthcheck": // usado pelo HEALTHCHECK, sem depender de curl na imagem
			_, port, _ := net.SplitHostPort(cfg.Listen)
			c := http.Client{Timeout: 3 * time.Second}
			resp, err := c.Get("http://127.0.0.1:" + port + "/healthz")
			if err != nil || resp.StatusCode != 200 {
				os.Exit(1)
			}
			return
		}
	}
	a, err := newApp(cfg)
	if err != nil {
		slog.Error("não iniciou", "err", err.Error())
		os.Exit(1)
	}
	for _, p := range cfg.Problems {
		slog.Warn("configuração a corrigir", "item", p)
	}
	if !cfg.SessionKey.Set() {
		slog.Warn("SESSION_SECRET ausente: reiniciar o container encerra as sessões")
	}
	srv := &http.Server{Addr: cfg.Listen, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	slog.Info("no ar", "version", version, "listen", cfg.Listen, "sonarr", cfg.Sonarr.Enabled(), "radarr", cfg.Radarr.Enabled(), "lidarr", cfg.Lidarr.Enabled())
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		slog.Error("servidor parou", "err", err.Error())
		os.Exit(1)
	}
}
