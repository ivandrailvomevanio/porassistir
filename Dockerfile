# Imagem do Por Assistir.
# O que é      dois estágios: compila o binário em Go e entrega só ele, sem sistema operacional.
# Por que      sem shell, gerenciador de pacotes nem bibliotecas, quase não há o que explorar ou atualizar.
#              Alternativa descartada: Alpine, que só servia para trazer os certificados.
# Arquiteturas o Go compila para amd64 e arm64 a partir de qualquer máquina, sem emulação, porque o
#              estágio final não executa nada (só COPY).
# Compilar     docker build --build-arg VERSION=0.3.2 -t porassistir:0.3.2 .
#              No podman, acrescentar --format docker: o formato OCI descarta o HEALTHCHECK.
# Depurar      não existe `docker exec ... sh`; usar `docker logs` e `/healthz`.

# Versão exata do Go: a mesma fonte gera o mesmo binário. Subir quando sair correção de segurança.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod *.go ./
COPY web/ web/
# CGO desligado = binário estático, condição para rodar em imagem vazia.
# -trimpath tira os caminhos da máquina que compilou; -s -w tiram a tabela de depuração.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /porassistir .

FROM scratch
ARG VERSION=dev
LABEL org.opencontainers.image.title="Por Assistir" \
      org.opencontainers.image.description="What arrived in Sonarr/Radarr and you have not watched in Jellyfin yet" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.source="https://github.com/ivandrailvomevanio/porassistir"
# Certificados públicos: para quem usa https entre o painel e o Jellyfin, o Sonarr ou o Radarr.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /porassistir /usr/local/bin/porassistir
COPY LICENSE /licenses/porassistir-AGPL-3.0.txt
# Licenças do que vai junto: a fonte embutida (OFL) e a biblioteca padrão do Go (BSD) exigem o texto na cópia.
COPY web/fonts/OFL.txt /licenses/NotoSans-OFL.txt
COPY --from=build /usr/local/go/LICENSE /licenses/Go-BSD-3-Clause.txt
# O coletor de lixo do Go trabalha para caber neste teto; o limite do compose fica acima.
ENV GOMEMLIMIT=44MiB
# Número, e não nome: a imagem vazia não tem /etc/passwd. 65532 é o "nonroot" usual em imagens mínimas.
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/usr/local/bin/porassistir","healthcheck"]
ENTRYPOINT ["/usr/local/bin/porassistir"]
