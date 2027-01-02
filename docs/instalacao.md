# Instalação

Tempo estimado: 10 minutos. Comandos para Linux; rode um bloco de cada vez, na ordem.

## O que você precisa

- Um servidor com Docker e o plugin Compose.
- Um Jellyfin funcionando, com pelo menos uma biblioteca.
- Opcional: Sonarr, Radarr e Lidarr.

O painel pode ficar no mesmo servidor do Jellyfin ou em outro que o alcance pela rede.

## 1. Conferir o Docker

```bash
docker compose version
```

Deve aparecer `Docker Compose version v2` ou mais novo.

| Apareceu | O que fazer |
|---|---|
| `docker: command not found` ou `'compose' is not a docker command` | instale pelo [guia oficial](https://docs.docker.com/engine/install/) |
| `permission denied` ao usar o Docker | rode `sudo usermod -aG docker $USER`, saia do servidor e entre de novo |

## 2. Baixar o painel

```bash
git clone https://github.com/ivandrailvomevanio/por-assistir-e-ouvir.git
cd por-assistir-e-ouvir
cp .env.example .env
chmod 600 .env
```

O `.env` é o único arquivo que você edita. O `chmod 600` impede que outros usuários do servidor leiam as suas chaves.

Todos os próximos comandos são dentro da pasta `por-assistir-e-ouvir`.

## 3. Descobrir o endereço do Jellyfin

Se o Jellyfin está neste mesmo servidor, veja o IP dele na rede:

```bash
hostname -I | awk '{print $1}'
```

Confira se o Jellyfin responde nesse endereço. Troque o IP pelo seu:

```bash
JELLYFIN=http://192.168.1.10:8096
curl -s $JELLYFIN/System/Info/Public; echo
```

Deve aparecer uma linha com `"ProductName":"Jellyfin Server"`. Se não aparecer nada, o IP ou a porta estão errados.

> **Não use `localhost` nem `127.0.0.1`.** Dentro do container isso é o próprio painel, e não o servidor.

## 4. Configurar e subir

Troque o IP pelo mesmo do passo anterior:

```bash
JELLYFIN=http://192.168.1.10:8096
sed -i "s|^JELLYFIN_URL=.*|JELLYFIN_URL=$JELLYFIN|" .env
sed -i "s|^#*SESSION_SECRET=.*|SESSION_SECRET=$(openssl rand -hex 32)|" .env
grep '^JELLYFIN_URL' .env
docker compose up -d
```

O `SESSION_SECRET` mantém as pessoas logadas quando o painel reinicia.

Espere 10 segundos e confira:

```bash
docker compose ps
curl -s http://localhost:8097/healthz; echo
```

Deve aparecer `(healthy)` na coluna STATUS e, embaixo, `{"status":"ok","version":"0.4.0"}`.

| Apareceu | O que fazer |
|---|---|
| `preencha o JELLYFIN_URL no arquivo .env` | o passo do `sed` não gravou; abra com `nano .env` e preencha |
| `port is already allocated` | outra aplicação usa a porta 8097; rode `echo "PORASSISTIR_PORT=8098" >> .env` e `docker compose up -d`, e use 8098 daqui em diante |
| STATUS com `Restarting` | veja o motivo com `docker compose logs --tail 20 por-assistir-e-ouvir` |

## 5. Entrar

Abra no navegador `http://IP-DO-SERVIDOR:8097` e entre com o seu usuário e senha **do Jellyfin**.

![Tela de entrada](img/entrada-pt.png)

Com o Quick Connect ligado no Jellyfin, dá para entrar sem digitar a senha: clique em **Entrar com Quick Connect** e aprove o código no Jellyfin já aberto.

| Aconteceu | O que fazer |
|---|---|
| a tela de entrada volta, sem mensagem de erro | o `.env` está com `COOKIE_SECURE=true` e você abriu por `http://`; ver [Problemas comuns](problemas-comuns.md#a-tela-de-entrada-volta-sem-erro) |
| **O Jellyfin não respondeu** | o container não alcança o Jellyfin; ver [Problemas comuns](problemas-comuns.md#o-jellyfin-não-respondeu) |

Só usa o Jellyfin? Terminou aqui.

## 6. Ligar o Sonarr e o Radarr (opcional)

Com eles o painel mostra também o que está baixando, o que falta e o que vem aí.

Pegue a chave de API de cada um em **Settings > General > API Key**:

![Chave de API no Sonarr](img/sonarr-chave-api.png)

No Radarr o caminho é o mesmo:

![Chave de API no Radarr](img/radarr-chave-api.png)

Troque os endereços e cole as chaves. O `read -s` não mostra o que você cola; é assim mesmo:

```bash
SONARR=http://192.168.1.10:8989
read -rsp "Chave do Sonarr: " K; echo
sed -i "s|^#*SONARR_URL=.*|SONARR_URL=$SONARR|; s|^#*SONARR_API_KEY=.*|SONARR_API_KEY=$K|" .env; unset K
```

```bash
RADARR=http://192.168.1.10:7878
read -rsp "Chave do Radarr: " K; echo
sed -i "s|^#*RADARR_URL=.*|RADARR_URL=$RADARR|; s|^#*RADARR_API_KEY=.*|RADARR_API_KEY=$K|" .env; unset K
```

Tem só um dos dois? Rode só o bloco dele. Depois aplique:

```bash
docker compose up -d
docker compose logs --tail 5 por-assistir-e-ouvir
```

A última linha deve ter `"sonarr":true` e `"radarr":true`. Recarregue a página: aparecem as seções **Séries** e **Filmes**.

| Aconteceu | O que fazer |
|---|---|
| **Sonarr recusou a chave de API** | a chave foi colada errada; repita o bloco |
| **Sonarr não respondeu** | endereço errado; teste com `curl -sI http://192.168.1.10:8989` |

## 7. Mostrar as músicas (opcional)

A seção **Músicas** aparece para quem tem uma biblioteca de músicas no Jellyfin. Ela mostra as últimas adicionadas e o que você ainda não ouviu.

![Seção de músicas](img/musica-pt.png)

Ainda não tem a biblioteca? No Jellyfin, com uma conta de administrador:

1. Se o Jellyfin roda em container, a pasta das músicas precisa estar montada nele, em `volumes`. Exemplo: `- /caminho/das/musicas:/data/music:ro`.
2. Abra **Painel de Controle > Bibliotecas > Adicionar biblioteca de mídia**.
3. Em **Tipo de conteúdo**, escolha **Músicas**; em **Pastas**, a pasta das músicas.
4. Clique em **Ok** e espere a leitura terminar.
5. Se alguém não vê a seção, confira em **Usuários > (a pessoa) > Acesso** se a biblioteca está liberada.

> **"Por ouvir" conta o que tocou no Jellyfin.** Música tocada em outro programa, como o Navidrome, não deixa marca lá. Para acertar, clique no ✓ do disco.

## 8. Ligar o Lidarr (opcional)

Com ele, a seção **Músicas** mostra também os discos que estão baixando, os próximos lançamentos e os lançados sem arquivo.

A chave fica no mesmo lugar, em **Settings > General > API Key**:

![Chave de API no Lidarr](img/lidarr-chave-api.png)

O primeiro comando cria as linhas do Lidarr, para quem tem um `.env` de antes da 0.4.0:

```bash
grep -q '^#*LIDARR_URL=' .env || printf '\n#LIDARR_URL=\n#LIDARR_API_KEY=\n#LIDARR_PUBLIC_URL=\n' >> .env
LIDARR=http://192.168.1.10:8686
read -rsp "Chave do Lidarr: " K; echo
sed -i "s|^#*LIDARR_URL=.*|LIDARR_URL=$LIDARR|; s|^#*LIDARR_API_KEY=.*|LIDARR_API_KEY=$K|" .env; unset K
docker compose up -d
docker compose logs --tail 5 por-assistir-e-ouvir
```

A última linha deve ter `"lidarr":true`.

Do Sonarr, do Radarr e do Lidarr o painel só lê. Ver [Segurança](seguranca.md).

## Próximos passos

- Abrir por `https://` e fora de casa com segurança: [Proxy reverso e HTTPS](proxy-reverso.md).
- Atualizar, voltar versão, trocar chave: [Operação](operacao.md).
- Todas as opções: [Configuração](configuracao.md).

## Desinstalar

```bash
docker compose down
cd .. && rm -rf por-assistir-e-ouvir
```

Isso apaga também o `.env`. O painel não guarda mais nada, e o Jellyfin, o Sonarr, o Radarr e o Lidarr não são alterados.
