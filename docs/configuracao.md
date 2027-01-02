# Configuração

Tudo fica no arquivo `.env`. Depois de mudar qualquer valor:

```bash
docker compose up -d
```

## Variáveis do painel

| Variável | Padrão | Para que serve |
|---|---|---|
| `JELLYFIN_URL` | nenhum, **obrigatória** | endereço do Jellyfin visto de dentro do container |
| `JELLYFIN_PUBLIC_URL` | igual a `JELLYFIN_URL` | endereço que o navegador abre ao clicar num título |
| `SONARR_URL` | vazio (desligado) | endereço do Sonarr visto de dentro do container |
| `SONARR_PUBLIC_URL` | igual a `SONARR_URL` | endereço do Sonarr para o navegador |
| `SONARR_API_KEY` | vazio | chave de API; obrigatória quando `SONARR_URL` está preenchida |
| `RADARR_URL` | vazio (desligado) | endereço do Radarr visto de dentro do container |
| `RADARR_PUBLIC_URL` | igual a `RADARR_URL` | endereço do Radarr para o navegador |
| `RADARR_API_KEY` | vazio | chave de API; obrigatória quando `RADARR_URL` está preenchida |
| `LIDARR_URL` | vazio (desligado) | endereço do Lidarr visto de dentro do container |
| `LIDARR_PUBLIC_URL` | igual a `LIDARR_URL` | endereço do Lidarr para o navegador |
| `LIDARR_API_KEY` | vazio | chave de API; obrigatória quando `LIDARR_URL` está preenchida |
| `SESSION_SECRET` | sorteado a cada início | texto que cifra o cookie de login; mínimo de 32 caracteres |
| `SESSION_DAYS` | `30` | dias até pedir login de novo (1 a 365) |
| `COOKIE_SECURE` | `true` | `true` para acesso por `https://`, `false` para `http://` |
| `ARR_ACCESS` | `admin` | quem vê o que ainda não está no Jellyfin: `admin` ou `all` |
| `ARRIVAL_DAYS` | `14` | por quantos dias um título conta como novo (1 a 90) |
| `UPCOMING_DAYS` | `14` | quantos dias à frente mostrar em "Próximos a exibir" e "Próximos lançamentos" (1 a 90) |
| `CACHE_SECONDS` | `30` | por quanto tempo uma resposta é reaproveitada (5 a 3600) |
| `LISTEN` | `:8080` | endereço e porta dentro do container; só para quem não usa o `compose.yaml` |

`SONARR_API_KEY`, `RADARR_API_KEY`, `LIDARR_API_KEY` e `SESSION_SECRET` aceitam também a forma `_FILE`, com o caminho de um arquivo. Se as duas estiverem preenchidas, vale o arquivo.

O `.env.example` já vem com `COOKIE_SECURE=false`, para o primeiro acesso por `http://` funcionar.

Valor inválido não derruba o painel: ele usa o padrão, avisa no log e mostra o nome da variável para quem é administrador do Jellyfin.

## Variáveis do Compose

| Variável | Padrão | Para que serve |
|---|---|---|
| `PORASSISTIR_VERSION` | `0.4.0` | versão instalada |
| `PORASSISTIR_IMAGE` | `ghcr.io/ivandrailvomevanio/por-assistir-e-ouvir` | nome da imagem |
| `PORASSISTIR_PORT` | `8097` | porta no servidor |
| `PORASSISTIR_BIND` | `0.0.0.0` | por qual endereço do servidor aceitar acesso; `127.0.0.1` quando o proxy está na mesma máquina |

## Por que dois endereços

O painel fala com o Jellyfin pela rede do servidor. Quando você clica num título, quem abre o Jellyfin é o **seu navegador**. Se os dois chegam ao Jellyfin pelo mesmo endereço, basta o `JELLYFIN_URL`. Se não, preencha também o `JELLYFIN_PUBLIC_URL`. O mesmo vale para o Sonarr, o Radarr e o Lidarr.

## Falar com o Jellyfin pelo nome do container

Útil quando tudo roda no mesmo Docker e você não quer depender do IP.

Descubra a rede do Jellyfin. Troque `jellyfin` pelo nome do seu container:

```bash
docker inspect jellyfin --format '{{range $n, $_ := .NetworkSettings.Networks}}{{$n}}{{"\n"}}{{end}}'
```

Crie o complemento com o nome que apareceu. O Compose lê o `compose.override.yaml` sozinho:

```bash
REDE=midia_default
cat > compose.override.yaml <<FIM
services:
  por-assistir-e-ouvir:
    networks: [default, midia]
networks:
  midia:
    external: true
    name: $REDE
FIM
```

Ajuste os endereços. O público passa a ser obrigatório, porque o navegador não conhece o nome do container:

```bash
PUBLICO=http://192.168.1.10:8096
sed -i "s|^JELLYFIN_URL=.*|JELLYFIN_URL=http://jellyfin:8096|; s|^#*JELLYFIN_PUBLIC_URL=.*|JELLYFIN_PUBLIC_URL=$PUBLICO|" .env
docker compose up -d
```

Se a rede do Jellyfin for a `bridge` padrão, os nomes não funcionam nela: continue usando o IP.

## Chaves em arquivo

Para quem não quer chaves no `.env` ou usa um cofre de segredos. O container roda como o usuário **65532**, que precisa conseguir ler o arquivo:

```bash
APP=sonarr    # ou radarr, ou lidarr
read -rsp "Chave do $APP: " K; echo
printf %s "$K" | sudo tee secrets/${APP}_api_key >/dev/null; unset K
sudo chown 65532:65532 secrets/${APP}_api_key
sudo chmod 400 secrets/${APP}_api_key
grep -q "^#*${APP^^}_API_KEY_FILE=" .env || echo "#${APP^^}_API_KEY_FILE=" >> .env
sed -i "s|^#*${APP^^}_API_KEY=.*|#${APP^^}_API_KEY=|; s|^#*${APP^^}_API_KEY_FILE=.*|${APP^^}_API_KEY_FILE=/run/secrets/${APP}_api_key|" .env
docker compose up -d
```

A chave do Sonarr, do Radarr e do Lidarr é relida a cada consulta: trocar o conteúdo do arquivo vale sem reiniciar. O `SESSION_SECRET_FILE` é lido só no início.

## Jellyfin com certificado próprio

Se o `JELLYFIN_URL` é `https://` com certificado de uma autoridade interna, o painel recusa a conexão. Entregue a ele o certificado da autoridade (arquivo `.crt` em formato PEM):

> Já tem um `compose.override.yaml`? O bloco abaixo o substitui. Nesse caso, acrescente a ele só as linhas de `environment`, dentro de `por-assistir-e-ouvir`.

```bash
cp /caminho/da/minha-ca.crt secrets/minha-ca.crt
chmod 644 secrets/minha-ca.crt
cat > compose.override.yaml <<'FIM'
services:
  por-assistir-e-ouvir:
    environment:
      SSL_CERT_DIR: /etc/ssl/certs:/run/secrets
FIM
docker compose up -d
```
