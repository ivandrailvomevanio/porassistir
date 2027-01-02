# Por Assistir e Ouvir

Jellyfin knows what you have watched. Sonarr and Radarr know what has arrived. No screen tells you **what arrived and you have not watched yet**. Por Assistir e Ouvir crosses the three and shows it on one page, for each person in the house. If Jellyfin has a music library, the page also shows the latest albums and the ones you have not listened to yet.

[Português](#português) · [Changelog](CHANGELOG.md)

![Por Assistir e Ouvir dashboard](docs/img/painel-en.png)

*Titles and posters in the screenshots are fictional.*

## What it shows

- What arrived in the last 14 days, what is downloading and what airs next, on a timeline.
- Where you stopped, the next episode, and every series and movie you have not finished.
- Monitored titles that still have no file.
- Music in Jellyfin: latest additions and what you have not played yet. With Lidarr, also what is downloading, about to be released or still missing.
- A ✓ button that marks a title as watched, or an album as listened to, in Jellyfin, with undo.

Interface in English and Portuguese, on phone, laptop and ultrawide.

## Quick start

You need Docker with Compose and a running Jellyfin. Sonarr, Radarr and Lidarr are optional.

```bash
git clone https://github.com/ivandrailvomevanio/por-assistir-e-ouvir.git
cd por-assistir-e-ouvir
cp .env.example .env
nano .env                 # set JELLYFIN_URL, e.g. http://192.168.1.10:8096 (not localhost)
docker compose up -d
```

Open `http://YOUR-SERVER:8097` and sign in with your Jellyfin account. Step by step, with what to do when something fails: [docs/instalacao.md](docs/instalacao.md) (in Portuguese).

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `JELLYFIN_URL` | **required** | Jellyfin address as seen from inside the container |
| `JELLYFIN_PUBLIC_URL` | same as above | address your browser opens when you click a title |
| `SONARR_URL`, `SONARR_API_KEY` | off | enables the Sonarr section |
| `RADARR_URL`, `RADARR_API_KEY` | off | enables the Radarr section |
| `LIDARR_URL`, `LIDARR_API_KEY` | off | adds downloads, upcoming and missing albums to the Music section |
| `SONARR_PUBLIC_URL`, `RADARR_PUBLIC_URL`, `LIDARR_PUBLIC_URL` | same as the URL | addresses for the browser |
| `SESSION_SECRET` | random at each start | keeps people signed in across restarts; 32+ characters |
| `SESSION_DAYS` | `30` | days until the next sign-in |
| `COOKIE_SECURE` | `true` | must be `false` for plain `http://`; `.env.example` ships with `false` |
| `ARR_ACCESS` | `admin` | who sees queue, missing and upcoming titles: `admin` or `all` |
| `ARRIVAL_DAYS`, `UPCOMING_DAYS` | `14` | time windows |
| `CACHE_SECONDS` | `30` | how long an answer is reused |

Keys can also come from files (`SONARR_API_KEY_FILE` and so on). Full reference: [docs/configuracao.md](docs/configuracao.md).

## Security in short

- Sonarr, Radarr and Lidarr are only read: the code can only `GET` a fixed list of paths. Their keys never reach the browser.
- The only thing written to Jellyfin is watched/unwatched and played/unplayed, with your own session, when you click.
- No database and no telemetry. Passwords are not stored.
- The container runs as non-root on a read-only filesystem, and the image has no shell or packages.
- Do not expose port 8097 to the internet; put it behind [HTTPS](docs/proxy-reverso.md).

Details: [docs/seguranca.md](docs/seguranca.md).

## How it differs

| Tool | Best at | Difference |
|---|---|---|
| Jellyfin home screen | playing and resuming | does not know what is downloading, missing or about to air |
| Seerr and similar | requesting new titles | centred on requests, not on what each person still has to watch |
| Homepage and similar | one page with links and widgets for everything | does not cross arrivals with what each person has watched |

Por Assistir e Ouvir does not download, request or play anything. It works alongside these tools.

## Tested with

| Component | Version |
|---|---|
| Jellyfin | 12.4 |
| Sonarr | 4.0.20 |
| Radarr | 7.0.3 |
| Lidarr | 3.1.6 |
| Image | linux/amd64; linux/arm64 tested under emulation |

Other versions may work but were not tested. The end-to-end test in [`verificacao/`](verificacao/README.md) starts a disposable Jellyfin and compares every list, item by item.

"Not listened to" means not played **in Jellyfin**. Music played in another app leaves no mark there; the ✓ button fixes that.

Coming from the old name, `porassistir` (0.3.2)? See [docs/operacao.md](docs/operacao.md#vindo-da-032).

## Why it exists

An alternative to make it easier to choose what the family watches and listens to at home, bringing Jellyfin, Sonarr, Radarr and Lidarr together. Built with Go and Docker. Each version is compared with the sources, item by item, by a separate checker, and scanned for vulnerabilities. The install guide was tested on a clean machine.

## Licence

Copyright (C) 2026 Ivandrailvom Evânio Dias. Licensed under [AGPL-3.0](LICENSE): you may use, change and share it. If you offer a modified version over a network, you must offer its source code to its users; the link in the page footer (`SOURCE` in `web/app.js`) is there for that.

Bundled components: [docs/licencas-de-terceiros.md](docs/licencas-de-terceiros.md). Independent project, not affiliated with Jellyfin, Sonarr, Radarr or Lidarr.

---

## Português

O Jellyfin sabe o que você já viu. O Sonarr e o Radarr sabem o que chegou. Nenhuma tela mostra **o que chegou e você ainda não viu**. O Por Assistir e Ouvir cruza os três e mostra isso em uma página, para cada pessoa da casa. Se o Jellyfin tem uma biblioteca de músicas, mostra também os últimos discos e os que você ainda não ouviu.

![Tela do Por Assistir e Ouvir](docs/img/painel-pt.png)

*Os títulos e os pôsteres das capturas são inventados.*

**Início rápido:** com Docker, Compose e um Jellyfin funcionando,

```bash
git clone https://github.com/ivandrailvomevanio/por-assistir-e-ouvir.git
cd por-assistir-e-ouvir
cp .env.example .env
nano .env                 # preencha o JELLYFIN_URL, ex.: http://192.168.1.10:8096 (não use localhost)
docker compose up -d
```

Abra `http://SEU-SERVIDOR:8097` e entre com a sua conta do Jellyfin.

**Por que existe:** é uma alternativa para facilitar a escolha do que a família assiste e ouve em casa, juntando Jellyfin, Sonarr, Radarr e Lidarr. Feita com Go e Docker.

**Licença:** [AGPL-3.0](LICENSE). Pode usar, mudar e distribuir. Quem oferecer uma versão modificada pela rede tem de oferecer o código dela.

**Documentação:**

| Quero | Leia |
|---|---|
| instalar passo a passo | [Instalação](docs/instalacao.md) |
| ver todas as opções | [Configuração](docs/configuracao.md) |
| usar HTTPS | [Proxy reverso](docs/proxy-reverso.md) |
| atualizar, voltar versão, trocar chave | [Operação](docs/operacao.md) |
| resolver um problema | [Problemas comuns](docs/problemas-comuns.md) |
| saber o que ele lê e grava | [Segurança](docs/seguranca.md) |
| entender, compilar e testar | [Arquitetura](docs/arquitetura.md) |
| ver as licenças | [Licenças de terceiros](docs/licencas-de-terceiros.md) |
