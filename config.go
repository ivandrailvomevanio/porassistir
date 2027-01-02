package main

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config vem só de variáveis de ambiente: a mesma imagem serve em qualquer
// ambiente e nada do local de instalação fica gravado nela.
type Config struct {
	Listen       string
	Jellyfin     Source
	Sonarr       Source
	Radarr       Source
	Lidarr       Source
	ArrivalDays  int           // janela do que conta como "chegou há pouco"
	UpcomingDays int           // janela dos próximos a exibir
	CacheTTL     time.Duration // curto: poupa as APIs sem deixar a tela velha
	SessionTTL   time.Duration
	SessionKey   Secret
	CookieSecure bool
	// ArrForAll libera a todos os usuários os itens que não estão no Jellyfin
	// deles (fila, faltantes, próximos). Desligado por padrão: esses títulos
	// não passam pelo controle dos pais nem pelas bibliotecas de cada pessoa.
	ArrForAll bool
	Problems  []string // configuração inválida ou ausente, mostrada na tela inicial
}

// Source é um sistema de origem. PublicURL é o endereço que o navegador abre;
// URL é o que o servidor usa (costuma ser o nome do container).
type Source struct {
	Name      string
	URL       string
	PublicURL string
	Key       Secret
}

func (s Source) Enabled() bool { return s.URL != "" }

// Secret lê o valor da variável ou do arquivo apontado por NOME_FILE. O arquivo
// é relido a cada uso para que a troca de chave (Vault Agent, por exemplo)
// valha sem reiniciar.
type Secret struct{ value, file string }

func (s Secret) Set() bool { return s.value != "" || s.file != "" }

func (s Secret) Get() (string, error) {
	if s.file == "" {
		return s.value, nil
	}
	b, err := os.ReadFile(s.file)
	if err != nil {
		return "", fmt.Errorf("arquivo de segredo ilegível: %s", s.file)
	}
	return strings.TrimSpace(string(b)), nil
}

func secretEnv(name string) Secret {
	return Secret{value: strings.TrimSpace(os.Getenv(name)), file: strings.TrimSpace(os.Getenv(name + "_FILE"))}
}

func loadConfig() *Config {
	c := &Config{Listen: envOr("LISTEN", ":8080")}
	bad := func(f string, a ...any) { c.Problems = append(c.Problems, fmt.Sprintf(f, a...)) }

	number := func(name string, def, min, max int) int {
		v := os.Getenv(name)
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < min || n > max {
			bad("%s: %d–%d", name, min, max)
			return def
		}
		return n
	}
	boolean := func(name string, def bool) bool {
		v := os.Getenv(name)
		if v == "" {
			return def
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad("%s: true | false", name)
			return def
		}
		return b
	}
	source := func(name, prefix string, needsKey bool) Source {
		s := Source{Name: name, Key: secretEnv(prefix + "_API_KEY")}
		s.URL = strings.TrimRight(os.Getenv(prefix+"_URL"), "/")
		s.PublicURL = strings.TrimRight(envOr(prefix+"_PUBLIC_URL", s.URL), "/")
		for _, kv := range [][2]string{{"_URL", s.URL}, {"_PUBLIC_URL", s.PublicURL}} {
			if kv[1] == "" {
				continue
			}
			u, err := url.Parse(kv[1])
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				bad("%s%s: http(s)://…", prefix, kv[0])
				s.URL = ""
			}
		}
		if needsKey && s.URL != "" {
			if !s.Key.Set() {
				bad("%s_API_KEY", prefix)
			} else if _, err := s.Key.Get(); err != nil {
				bad("%s_API_KEY_FILE", prefix)
			}
		}
		return s
	}

	c.Jellyfin = source("Jellyfin", "JELLYFIN", false)
	if os.Getenv("JELLYFIN_URL") == "" {
		bad("JELLYFIN_URL")
	}
	c.Sonarr = source("Sonarr", "SONARR", true)
	c.Radarr = source("Radarr", "RADARR", true)
	c.Lidarr = source("Lidarr", "LIDARR", true)
	c.ArrivalDays = number("ARRIVAL_DAYS", 14, 1, 90)
	c.UpcomingDays = number("UPCOMING_DAYS", 14, 1, 90)
	c.CacheTTL = time.Duration(number("CACHE_SECONDS", 30, 5, 3600)) * time.Second
	c.SessionTTL = time.Duration(number("SESSION_DAYS", 30, 1, 365)) * 24 * time.Hour
	c.SessionKey = secretEnv("SESSION_SECRET")
	if v, err := c.SessionKey.Get(); err != nil {
		bad("SESSION_SECRET_FILE")
	} else if v != "" && len(v) < 32 {
		bad("SESSION_SECRET: >= 32")
	}
	c.CookieSecure = boolean("COOKIE_SECURE", true)
	switch envOr("ARR_ACCESS", "admin") {
	case "all":
		c.ArrForAll = true
	case "admin":
	default:
		bad("ARR_ACCESS: admin | all")
	}
	return c
}

func envOr(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}
