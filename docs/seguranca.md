# Segurança

## O que o painel lê e o que grava

| Sistema | Lê | Grava |
|---|---|---|
| Jellyfin | bibliotecas, o que você viu e ouviu, sessões ativas, pôsteres | **sim:** marca como visto ou ouvido, e desfaz, só quando você clica em ✓ ou em Desfazer; além do login e do logout |
| Sonarr | séries, fila, calendário, faltantes, histórico, pôsteres | nada |
| Radarr | filmes, fila, pôsteres | nada |
| Lidarr | discos, fila, calendário, faltantes, histórico, capas | nada |

As chaves do Sonarr, do Radarr e do Lidarr dão acesso total a eles, porque eles não oferecem chave só de leitura. Por isso o painel só tem código para fazer `GET` numa lista fixa de endereços; qualquer outro pedido é recusado antes de sair.

As gravações no Jellyfin usam a sua própria sessão. O Jellyfin confere a permissão, e o painel não consegue marcar nada na conta de outra pessoa.

## Onde fica cada coisa

| Item | Onde fica | Chega ao navegador? |
|---|---|---|
| Senha do Jellyfin | em lugar nenhum; vai direto para o Jellyfin no login | é digitada nele |
| Sessão | cookie cifrado (AES-256-GCM), inacessível a scripts, só enviado ao próprio painel | sim, cifrada |
| Chaves do Sonarr, do Radarr e do Lidarr | `.env` ou arquivo em `secrets/` | nunca |
| Dados da biblioteca | memória, por segundos | só o que a pessoa pode ver |

Não há banco de dados nem telemetria. O painel só fala com os endereços que você configurou, e a página não carrega nada de terceiros.

## Quem vê o quê

- Cada pessoa vê as próprias bibliotecas e o próprio "visto" e "ouvido", conforme o Jellyfin.
- A fila, os faltantes e os próximos não existem no Jellyfin, então não passam pelo controle dos pais dele. Por padrão, só administradores os veem.
- `ARR_ACCESS=all` mostra esses títulos a **todos** os usuários, inclusive contas de criança.

## Proteções do container

Roda sem root, com sistema de arquivos somente leitura, sem permissões especiais do kernel e com limite de memória e de processos. A imagem tem só o binário, os certificados públicos e os textos de licença: não há shell.

## O que não fazer

- **Não abra a porta 8097 para a internet.** Use um [proxy com HTTPS](proxy-reverso.md) ou uma VPN.
- Não use `COOKIE_SECURE=false` com acesso por HTTPS.
- Não publique o `.env` nem a pasta `secrets/`. O `.gitignore` já os exclui.
- Não exponha o Sonarr, o Radarr e o Lidarr só para os links funcionarem fora de casa. Eles podem ficar internos; o painel continua mostrando os dados.

## Limites conhecidos

- O bloqueio de tentativas é por usuário e endereço IP de quem acessa. Atrás de um proxy, todos chegam com o IP do proxy: cinco erros num usuário bloqueiam esse usuário para todos por 5 minutos.
- Sair do painel encerra a sessão no Jellyfin. Se o Jellyfin estiver fora do ar nessa hora, o cookie some, mas a sessão continua registrada nele; apague em **Painel de Controle > Dispositivos**.

## Se uma chave vazar

1. Gere outra no Sonarr, no Radarr ou no Lidarr: a antiga para de valer na hora.
2. Grave a nova no painel: [Trocar uma chave de API](operacao.md#trocar-uma-chave-de-api).
