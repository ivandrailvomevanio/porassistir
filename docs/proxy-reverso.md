# Proxy reverso e HTTPS

Use HTTPS sempre que o painel sair do primeiro teste: a senha do Jellyfin passa por ele.

O painel ocupa um endereço inteiro, como `por-assistir-e-ouvir.exemplo.com`. Não funciona dentro de uma subpasta, como `exemplo.com/por-assistir-e-ouvir`.

## Nginx

Este exemplo supõe o Nginx no mesmo servidor do painel, e um certificado já emitido. Troque o nome e os caminhos do certificado nas três primeiras linhas do bloco:

```bash
NOME=por-assistir-e-ouvir.exemplo.com
CERT=/etc/letsencrypt/live/$NOME/fullchain.pem
CHAVE=/etc/letsencrypt/live/$NOME/privkey.pem
sudo tee /etc/nginx/conf.d/por-assistir-e-ouvir.conf >/dev/null <<FIM
server {
    listen 80;
    server_name $NOME;
    return 301 https://\$host\$request_uri;
}

server {
    listen 443 ssl;
    http2 on;
    server_name $NOME;

    ssl_certificate     $CERT;
    ssl_certificate_key $CHAVE;
    ssl_protocols       TLSv1.2 TLSv1.3;

    location / {
        proxy_pass http://127.0.0.1:8097;
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        # Marcar uma série longa como vista grava episódio por episódio.
        proxy_read_timeout 60s;
    }
}
FIM
sudo nginx -t && sudo systemctl reload nginx
```

O `nginx -t` deve terminar em `test is successful`. Se reclamar de `http2`, seu Nginx é anterior ao 1.25.1: apague a linha `http2 on;` e troque `listen 443 ssl;` por `listen 443 ssl http2;`.

Agora avise o painel de que o acesso é por HTTPS e feche a porta direta. Rode na pasta `por-assistir-e-ouvir`:

```bash
sed -i "s|^#*COOKIE_SECURE=.*|COOKIE_SECURE=true|; s|^#*PORASSISTIR_BIND=.*|PORASSISTIR_BIND=127.0.0.1|" .env
docker compose up -d
```

Confira:

```bash
NOME=por-assistir-e-ouvir.exemplo.com
curl -s https://$NOME/healthz; echo
curl -sI http://$NOME/ | grep -i location
```

Deve aparecer `"status":"ok"` e o redirecionamento para `https://`.

Se o Jellyfin também passa pelo proxy, preencha o `JELLYFIN_PUBLIC_URL` com o endereço `https://` dele, para os links abrirem certo.

## Outros proxies

O que qualquer proxy precisa fazer:

| Ponto | Valor |
|---|---|
| Destino | `http://IP-DO-SERVIDOR:8097` |
| WebSocket | não usa |
| Tempo limite de resposta | 60 segundos |
| Caminho | raiz (`/`), sem subpasta |
| Cabeçalhos | nenhum obrigatório |

## Proxy em outra máquina

Deixe `PORASSISTIR_BIND=0.0.0.0` e libere a porta 8097 no firewall só para o IP do proxy. Atenção: portas publicadas pelo Docker passam por cima das regras do `ufw`; a regra tem de ir na cadeia `DOCKER-USER` ou no firewall da rede.
