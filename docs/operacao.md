# Operação

Todos os comandos são dentro da pasta `por-assistir-e-ouvir`.

## Ver se está bem

```bash
docker compose ps
curl -s http://localhost:8097/healthz; echo
```

`(healthy)` e `"status":"ok"` querem dizer que o painel está no ar. Eles **não** dizem que o Jellyfin está: isso aparece na própria tela e no log.

## Ler o log

```bash
docker compose logs --tail 50 por-assistir-e-ouvir
docker compose logs --tail 200 por-assistir-e-ouvir | grep WARN
```

Uma linha JSON por evento. O log não traz usuário, senha nem chave.

| `msg` | Significado |
|---|---|
| `no ar` | iniciou; mostra a versão e se o Sonarr, o Radarr e o Lidarr estão ligados |
| `request` | um acesso, com rota, código e tempo em milissegundos |
| `origem com falha` | Jellyfin, Sonarr, Radarr ou Lidarr não respondeu ou recusou; `source` diz qual |
| `login recusado` | usuário ou senha errados; `remote` é o IP de quem tentou (o do proxy, se houver) |
| `configuração a corrigir` | variável ausente ou inválida; `item` diz qual |
| `SESSION_SECRET ausente` | funciona, mas todos entram de novo a cada reinício |

O Docker guarda no máximo três arquivos de 5 MB.

## Atualizar

Veja o número e as mudanças da versão nova em [Releases](https://github.com/ivandrailvomevanio/por-assistir-e-ouvir/releases) e troque na primeira linha:

```bash
NOVA=0.4.0
cp .env .env.antes
git pull
sed -i "s|^PORASSISTIR_VERSION=.*|PORASSISTIR_VERSION=$NOVA|" .env
docker compose up -d
sleep 10; curl -s http://localhost:8097/healthz; echo
```

O `healthz` deve mostrar a versão nova. O painel fica fora por poucos segundos e, com `SESSION_SECRET` definido, ninguém precisa entrar de novo.

## Vindo da 0.3.2

A 0.4.0 mudou o nome do projeto, da imagem e do container. O container antigo ocupa a porta, então ele sai antes. Na pasta `porassistir`:

```bash
cp .env .env.antes
docker compose down
git remote set-url origin https://github.com/ivandrailvomevanio/por-assistir-e-ouvir.git
git checkout main
git pull
sed -i "s|^PORASSISTIR_VERSION=.*|PORASSISTIR_VERSION=0.4.0|" .env
if [ -f compose.override.yaml ]; then sed -i.antes 's|^  porassistir:|  por-assistir-e-ouvir:|' compose.override.yaml; fi
docker compose up -d
sleep 10; curl -s http://localhost:8097/healthz; echo
```

A linha do `compose.override.yaml` só age para quem criou esse arquivo: ele cita o serviço pelo nome, que mudou. Se outro container ou o proxy chama o painel pelo nome `porassistir`, troque lá também por `por-assistir-e-ouvir`.

O seu `.env` continua valendo e, com `SESSION_SECRET` definido, ninguém precisa entrar de novo. A pasta pode manter o nome antigo. Para voltar à 0.3.2:

```bash
docker compose down
git checkout v0.3.2
cp .env.antes .env
if [ -f compose.override.yaml.antes ]; then mv compose.override.yaml.antes compose.override.yaml; fi
docker compose up -d
sleep 10; curl -s http://localhost:8097/healthz; echo
```

Para atualizar de novo depois disso, rode outra vez o primeiro bloco.

## Voltar versão

Variável que a versão antiga não conhece é ignorada; não precisa apagar.

Não há banco de dados: voltar é só trocar o número. O bloco usa a versão guardada no `.env.antes` pela atualização; para outra, escreva o número na primeira linha.

```bash
ANTERIOR=$(grep '^PORASSISTIR_VERSION=' .env.antes | cut -d= -f2); echo "$ANTERIOR"
sed -i "s|^PORASSISTIR_VERSION=.*|PORASSISTIR_VERSION=$ANTERIOR|" .env
docker compose up -d
sleep 10; curl -s http://localhost:8097/healthz; echo
```

## Trocar uma chave de API

Gere a chave nova no Sonarr, no Radarr ou no Lidarr em **Settings > General**, no botão ao lado da API Key, e grave no painel:

```bash
APP=SONARR    # ou RADARR, ou LIDARR
read -rsp "Chave nova do $APP: " K; echo
sed -i "s|^#*${APP}_API_KEY=.*|${APP}_API_KEY=$K|" .env; unset K
docker compose up -d
```

Com a chave em arquivo, basta trocar o conteúdo do arquivo; ver [Configuração](configuracao.md#chaves-em-arquivo).

## Encerrar todas as sessões

Trocar o `SESSION_SECRET` obriga todos a entrar de novo:

```bash
sed -i "s|^#*SESSION_SECRET=.*|SESSION_SECRET=$(openssl rand -hex 32)|" .env
docker compose up -d
```

As sessões do painel também aparecem no Jellyfin em **Painel de Controle > Dispositivos**, com o nome `por-assistir-e-ouvir`. Apagar o dispositivo lá derruba só aquela pessoa.

## Backup

Guarde o `.env`, a pasta `secrets/` e o `compose.override.yaml`, se você os usa. O painel não grava mais nada.

## Monitorar

Consulte `GET /healthz` e espere código 200. Para saber também das origens, procure `origem com falha` no log.
