package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

// Session viaja cifrada no cookie: não há banco, e reiniciar o container não
// derruba ninguém (se SESSION_SECRET estiver definido). O token é o do próprio
// usuário no Jellyfin; a senha nunca entra aqui.
type Session struct {
	Token    string    `json:"t"`
	DeviceID string    `json:"d"`
	UserID   string    `json:"u"`
	Admin    bool      `json:"a,omitempty"` // só vale enquanto o Jellyfin não responde
	Expires  time.Time `json:"e"`
}

// quickConnect guarda o segredo do pedido enquanto a pessoa aprova o código.
type quickConnect struct {
	Secret   string    `json:"s"`
	DeviceID string    `json:"d"`
	Expires  time.Time `json:"e"`
}

const (
	sessionCookie = "sessao"
	quickCookie   = "qc"
)

type sealer struct {
	aead   cipher.AEAD
	secure bool
}

func newSealer(secret string, secure bool) (*sealer, error) {
	key := make([]byte, 32)
	if secret == "" {
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	} else {
		sum := sha256.Sum256([]byte(secret))
		copy(key, sum[:])
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	return &sealer{aead: aead, secure: secure}, err
}

// seal amarra o nome do cookie ao conteúdo (dado autenticado), para que um
// cookie de Quick Connect nunca possa ser apresentado como sessão.
func (s *sealer) seal(name string, v any) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, []byte(name))), nil
}

func (s *sealer) open(name, text string, v any) error {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return errors.New("cookie inválido")
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(name))
	if err != nil {
		return errors.New("cookie inválido")
	}
	return json.Unmarshal(plain, v)
}

func (s *sealer) set(w http.ResponseWriter, name string, v any, ttl time.Duration) error {
	text, err := s.seal(name, v)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(name, text, int(ttl.Seconds())))
	return nil
}

func (s *sealer) clear(w http.ResponseWriter, name string) {
	http.SetCookie(w, s.cookie(name, "", -1))
}

func (s *sealer) cookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode}
}

func (s *sealer) session(r *http.Request) (*Session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, false
	}
	var v Session
	if s.open(sessionCookie, c.Value, &v) != nil || v.Token == "" || time.Now().After(v.Expires) {
		return nil, false
	}
	return &v, true
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// limiter segura tentativas de senha: conta falhas por chave numa janela.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func (l *limiter) recent(key string, now time.Time) []time.Time {
	keep := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	return keep
}

func (l *limiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := l.recent(key, time.Now())
	if len(keep) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = keep
	}
	return len(keep) >= l.max
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 2000 { // não deixa a memória crescer com chaves inventadas
		for k := range l.hits {
			if len(l.recent(k, now)) == 0 {
				delete(l.hits, k)
			}
		}
		if len(l.hits) > 2000 {
			l.hits = map[string][]time.Time{}
		}
	}
	l.hits[key] = append(l.recent(key, now), now)
}
