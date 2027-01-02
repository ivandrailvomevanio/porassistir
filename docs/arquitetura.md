# Arquitetura

"Chegou" só existe no Sonarr, no Radarr e no Lidarr. "Visto" e "ouvido" só existem no Jellyfin, e são por pessoa. O painel cruza os dois lados.

```mermaid
flowchart LR
    N[Navegador] -->|cookie cifrado| P[Por Assistir e Ouvir]
    P -->|sessão da pessoa| J[Jellyfin]
    P -->|chave, só GET| S[Sonarr]
    P -->|chave, só GET| R[Radarr]
    P -->|chave, só GET| L[Lidarr]
    N -.->|clique num título| J
```

É um binário em Go, só com a biblioteca padrão, com a página embutida. Não tem banco: o estado está no cookie de cada pessoa e nos próprios sistemas.

## Login e leitura

```mermaid
sequenceDiagram
    participant N as Navegador
    participant P as Por Assistir e Ouvir
    participant J as Jellyfin
    participant A as Sonarr, Radarr e Lidarr
    N->>P: usuário e senha
    P->>J: autentica
    J-->>P: sessão da pessoa
    P-->>N: cookie cifrado
    N->>P: pede as listas
    par ao mesmo tempo
        P->>J: o que há e o que foi visto
    and
        P->>A: o que chegou, o que falta, a fila
    end
    P-->>N: listas cruzadas
```

## Decisões

| Decisão | Por quê | Alternativa descartada |
|---|---|---|
| Cruzar por ID (TVDB, TMDB, IMDb) e número do episódio | títulos se repetem e mudam com o idioma | comparar nomes |
| Disco cruzado pelo ID do MusicBrainz: primeiro o grupo de lançamento, depois a edição | artista costuma ter discos diferentes com o mesmo nome; o grupo junta as edições do mesmo disco | comparar artista e título |
| Música vem do Jellyfin; o Lidarr só completa | quem não usa Lidarr também vê os discos, e só o Jellyfin sabe o que cada um ouviu | depender do Lidarr |
| Disco "por ouvir" = nenhuma faixa tocada pela pessoa | o Jellyfin não marca o disco inteiro como ouvido, só as faixas | exigir todas as faixas |
| A tela avisa que conta o que tocou no Jellyfin | quem ouve por outro programa não deixa marca lá; o ✓ corrige | esconder a lista |
| Ler do Lidarr só os discos que chegaram | a coleção inteira passa de 6 KB por disco e não caberia em 64 MB | pedir tudo |
| Login do próprio Jellyfin | cada pessoa vê só o que é dela, sem cadastro novo | uma chave de administrador para todos |
| Sessão no cookie cifrado | dispensa banco e sobrevive a reinício | sessão em memória ou Redis |
| Uma seção por origem | se o Sonarr cai, o resto continua na tela | uma resposta única |
| Resposta reaproveitada por 30 segundos | várias pessoas e abas não multiplicam consultas | consultar sempre |
| Imagem vazia (`scratch`) | sem shell nem pacotes para atualizar | Alpine |

## Arquivos

| Arquivo | O que faz |
|---|---|
| `main.go` | rotas, cabeçalhos de segurança, login |
| `config.go` | variáveis de ambiente |
| `session.go` | cookie cifrado e limite de tentativas |
| `upstream.go` | lista de endereços permitidos e cache |
| `jellyfin.go`, `arr.go`, `lidarr.go` | leitura e cruzamento |
| `music.go` | músicas do Jellyfin: últimas adicionadas e por ouvir |
| `seen.go` | marcar como visto ou ouvido e desfazer |
| `web/` | página, estilos, textos em português e inglês, fonte |
| `verificacao/` | testes de ponta a ponta |

## Compilar

Só precisa do Docker. Na pasta do projeto, com o `.env` já preenchido:

```bash
docker compose -f compose.yaml -f compose.build.yaml up -d --build
```

Para as duas arquiteturas, sem subir nada:

```bash
VERSAO=0.4.0
docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION=$VERSAO -t por-assistir-e-ouvir:$VERSAO .
```

O arm64 é gerado por compilação cruzada; não precisa de emulador.

## Testar

Testes de unidade, sem instalar o Go:

```bash
docker run --rm -v "$PWD":/src:ro -w /src golang:1.27.5-alpine go test ./...
```

De ponta a ponta, com um Jellyfin de verdade, descartável, e Sonarr, Radarr e Lidarr simulados. O `provar-lidarr.py` usa um Lidarr de verdade e precisa de internet. Exige Python 3, ffmpeg e 3 GB livres em `/var/tmp`:

```bash
cd verificacao
IMAGEM=ghcr.io/ivandrailvomevanio/por-assistir-e-ouvir:0.4.0
python3 verificar.py lab --imagem $IMAGEM
./provar-ja-vi.sh $IMAGEM
python3 provar-lidarr.py --imagem $IMAGEM
```

Os três terminam em `APROVADO` ou `REPROVADO`. Detalhes em [verificacao/README.md](../verificacao/README.md).
