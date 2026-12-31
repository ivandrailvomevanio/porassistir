# Verificação do Por Assistir

Confere, item por item, se o painel mostra o mesmo que o Jellyfin, o Sonarr e o Radarr. Termina em **APROVADO** (código 0) ou **REPROVADO** (código 1). Rodar a cada versão nova.

| Arquivo | O que é |
|---|---|
| `verificar.py` | programa principal; só biblioteca padrão do Python; não usa código do painel |
| `laboratorio.py` | sobe Jellyfin real, Sonarr e Radarr simulados e o painel, com os casos difíceis; destrói tudo no fim |
| `provar-ja-vi.sh` | prova o botão ✓ e o Desfazer, a única gravação do painel |
| `tela.mjs` | abre o painel no Chrome: celular, notebook, ultrawide, pt e en, links |
| `demonstracao.py`, `capturas.mjs` | geram as capturas de `docs/img/` com títulos e pôsteres inventados |

## Laboratório

Não toca em nada de verdade. Leva de 1 a 3 minutos, conforme a máquina.

```bash
IMAGEM=ghcr.io/ivandrailvomevanio/porassistir:0.3.2
python3 verificar.py lab --imagem $IMAGEM
./provar-ja-vi.sh $IMAGEM
```

Exige Docker ou Podman, Python 3, ffmpeg e 3 GB livres em `/var/tmp`. `TMPDIR` troca a pasta; `JELLYFIN_IMAGE` troca a versão do Jellyfin; `--manter` pausa antes de destruir.

Para testar também no navegador, com Node e Chrome instalados:

```bash
IMAGEM=ghcr.io/ivandrailvomevanio/porassistir:0.3.2
mkdir -p /var/tmp/pw && (cd /var/tmp/pw && npm i playwright-core)
PLAYWRIGHT_DIR=/var/tmp/pw python3 verificar.py lab --imagem $IMAGEM --tela /var/tmp/capturas
```

## Instalação de verdade (só lê)

```bash
export PAINEL_URL=https://porassistir.exemplo.com JELLYFIN_URL=https://jellyfin.exemplo.com
export SONARR_URL=http://192.168.1.10:8989 SONARR_API_KEY_FILE=$HOME/sonarr.chave
export RADARR_URL=http://192.168.1.10:7878 RADARR_API_KEY_FILE=$HOME/radarr.chave
python3 verificar.py real
```

Sem `JELLYFIN_USER`, mostra **dois** códigos de Quick Connect para aprovar (um para o painel, um para o verificador) e encerra as duas sessões no fim. Se algo muda durante a leitura, confere de novo antes de reprovar.

## Limites conhecidos
- No laboratório, o Sonarr e o Radarr são simulados; quem prova o comportamento real deles é o modo `real`.
- O laboratório usa cache de 5 s. Na instalação padrão, uma mudança leva até 30 s (cache) + 60 s (atualização da tela).
