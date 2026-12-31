# Histórico de versões

Versões publicadas: a partir da 0.3.2. As anteriores foram de uso interno.

## 0.3.2 — 2026-12-31
- Primeira versão pública, sob a licença AGPL-3.0.
- Link para o código-fonte na tela de entrada e no rodapé.

## 0.3.1 — 2026-12-31
- Imagem sem sistema operacional: só o binário, os certificados e as licenças. Metade do tamanho.
- Compilado com o Go 1.27.5, que corrige falhas de segurança da versão anterior.
- Imagem também para arm64.
- `compose.yaml`, `.env.example` e documentação.
- Nenhuma mudança na tela.

## 0.3.0 — 2026-12-29
- Botão ✓ para marcar como visto no Jellyfin, com **Desfazer**. Desfazer devolve também o ponto em que você parou.
- Todo pôster de série mostra quantos episódios faltam ver.
- "A seguir" não sugere mais uma série que já está em "Continuar assistindo".
- Sem download em andamento, a caixa "Baixando" sai da linha do tempo.

## 0.2.1 — 2026-12-29
- Corrigido: série presente em duas bibliotecas perdia episódios da lista.
- Corrigido: com o Jellyfin fora do ar, a tela dizia que tudo já tinha sido visto.
- Corrigido: era possível pedir o pôster de um título de biblioteca sem acesso.
- Corrigido: fila com mais de 200 itens mostrava o total errado.
- O nome do título é sempre o do Jellyfin, quando ele existe lá.

## 0.2.0 — 2026-12-29
- Visual novo, com destaque para "Continue de onde parou".

## 0.1.0 — 2026-12-29
- Primeira versão: Jellyfin, Sonarr e Radarr em uma página, com login do Jellyfin e Quick Connect.
