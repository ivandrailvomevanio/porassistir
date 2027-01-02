# Verificação do Por Assistir e Ouvir

Confere, item por item, se o painel mostra o mesmo que o Jellyfin, o Sonarr, o Radarr e o Lidarr. Termina em **APROVADO** (código 0) ou **REPROVADO** (código 1). Rodar a cada versão nova.

| Arquivo | O que é |
|---|---|
| `verificar.py` | programa principal; só biblioteca padrão do Python; não usa código do painel |
| `laboratorio.py` | sobe Jellyfin real, Sonarr, Radarr e Lidarr simulados e o painel, com os casos difíceis; destrói tudo no fim |
| `provar-lidarr.py` | confere a seção de músicas contra um Lidarr de verdade, descartável; precisa de internet |
| `provar-ja-vi.sh` | prova o botão ✓ e o Desfazer, a única gravação do painel |
| `tela.mjs` | abre o painel no Chrome: celular, notebook, ultrawide, pt e en, links |
| `demonstracao.py`, `capturas.mjs` | geram as capturas de `docs/img/` com títulos e pôsteres inventados |

## Laboratório

Não toca em nada de verdade. Leva de 1 a 3 minutos, conforme a máquina.

```bash
IMAGEM=ghcr.io/ivandrailvomevanio/por-assistir-e-ouvir:0.4.0
python3 verificar.py lab --imagem $IMAGEM
./provar-ja-vi.sh $IMAGEM
python3 provar-lidarr.py --imagem $IMAGEM
```

Exige Docker ou Podman, Python 3, ffmpeg e 3 GB livres em `/var/tmp`. `TMPDIR` troca a pasta; `JELLYFIN_IMAGE` troca a versão do Jellyfin; `--manter` pausa antes de destruir. `--comparar IMAGEM` prova que, sem o Lidarr, as respostas são iguais às de uma versão anterior.

Para testar também no navegador, com Node e Chrome instalados:

```bash
IMAGEM=ghcr.io/ivandrailvomevanio/por-assistir-e-ouvir:0.4.0
mkdir -p /var/tmp/pw && (cd /var/tmp/pw && npm i playwright-core)
PLAYWRIGHT_DIR=/var/tmp/pw python3 verificar.py lab --imagem $IMAGEM --tela /var/tmp/capturas
```

## Instalação de verdade (só lê)

```bash
export PAINEL_URL=https://por-assistir-e-ouvir.exemplo.com JELLYFIN_URL=https://jellyfin.exemplo.com
export SONARR_URL=http://192.168.1.10:8989 SONARR_API_KEY_FILE=$HOME/sonarr.chave
export RADARR_URL=http://192.168.1.10:7878 RADARR_API_KEY_FILE=$HOME/radarr.chave
export LIDARR_URL=http://192.168.1.10:8686 LIDARR_API_KEY_FILE=$HOME/lidarr.chave
python3 verificar.py real
```

Sem `JELLYFIN_USER`, mostra **dois** códigos de Quick Connect para aprovar (um para o painel, um para o verificador) e encerra as duas sessões no fim. Se algo muda durante a leitura, confere de novo antes de reprovar.

## Limites conhecidos
- No laboratório, o Sonarr, o Radarr e o Lidarr são simulados; quem prova o comportamento real é o modo `real` e, no Lidarr, o `provar-lidarr.py`.
- O laboratório usa cache de 5 s. Na instalação padrão, uma mudança leva até 30 s (cache) + 60 s (atualização da tela).
