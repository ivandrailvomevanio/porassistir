# Problemas comuns

Comece sempre pelo log, na pasta `por-assistir-e-ouvir`:

```bash
docker compose logs --tail 30 por-assistir-e-ouvir
```

## A tela de entrada volta, sem erro

**Causa:** `COOKIE_SECURE=true` com acesso por `http://`. O navegador descarta o cookie de login.

**Confirmar:**

```bash
grep '^COOKIE_SECURE' .env
docker compose logs --tail 30 por-assistir-e-ouvir | grep -E '/api/(login|me)'
```

O login aparece com `"status":200` e, logo depois, `/api/me` com `"status":401`.

**Consertar:** passe a usar `https://` ([como fazer](proxy-reverso.md)) ou, na rede de casa:

```bash
sed -i "s|^#*COOKIE_SECURE=.*|COOKIE_SECURE=false|" .env
docker compose up -d
```

## O Jellyfin não respondeu

**Causa:** o endereço em `JELLYFIN_URL` não funciona **de dentro do container**. Quase sempre é `localhost`, IP errado ou firewall.

**Confirmar:** teste de dentro da rede do painel:

```bash
URL=$(grep '^JELLYFIN_URL=' .env | cut -d= -f2-); echo "$URL"
docker run --rm --network por-assistir-e-ouvir_default docker.io/library/alpine:3.25 wget -qO- -T 5 "$URL/System/Info/Public"; echo
```

| Resultado | Conserto |
|---|---|
| mostra `Jellyfin Server` | o endereço está certo; recarregue a página |
| `Connection refused` com `localhost` ou `127.0.0.1` | troque pelo IP do servidor |
| `Connection refused` com o IP | porta errada, ou o Jellyfin está parado |
| `timed out` | firewall no caminho; com `ufw`: `sudo ufw allow from 172.16.0.0/12 to any port 8096 proto tcp` |
| `bad address` | o nome não existe para o container; use o IP |

Corrigir o endereço:

```bash
JELLYFIN=http://192.168.1.10:8096
sed -i "s|^JELLYFIN_URL=.*|JELLYFIN_URL=$JELLYFIN|" .env
docker compose up -d
```

## Clico no título e o Jellyfin não abre

**Causa:** o link usa um endereço que só o servidor conhece.

**Consertar:** informe o endereço que você digita no navegador:

```bash
PUBLICO=http://192.168.1.10:8096
sed -i "s|^#*JELLYFIN_PUBLIC_URL=.*|JELLYFIN_PUBLIC_URL=$PUBLICO|" .env
docker compose up -d
```

## Sonarr, Radarr ou Lidarr recusou a chave de API

**Causa:** chave errada ou trocada.

**Confirmar:** `200` é chave certa, `401` é chave errada e `000` é endereço errado:

```bash
APP=SONARR; API=v3    # ou RADARR com v3, ou LIDARR com v1
URL=$(grep "^${APP}_URL=" .env | cut -d= -f2-)
CHAVE=$(grep "^${APP}_API_KEY=" .env | cut -d= -f2-)
curl -s -o /dev/null -w '%{http_code}\n' -H "X-Api-Key: $CHAVE" "$URL/api/$API/system/status"
```

**Consertar:** ver [Trocar uma chave de API](operacao.md#trocar-uma-chave-de-api).

## "Sonarr não respondeu", mas ele está no ar

Se a chave está em arquivo, o painel pode não conseguir lê-lo.

**Confirmar:**

```bash
docker compose logs por-assistir-e-ouvir | grep -E 'API_KEY_FILE|segredo ilegível' | tail -3
sudo ls -ln secrets/
```

**Consertar:** o dono precisa ser 65532:

```bash
APP=sonarr    # ou radarr, ou lidarr
sudo chown 65532:65532 secrets/${APP}_api_key
sudo chmod 400 secrets/${APP}_api_key
```

Vale na hora, sem reiniciar.

## Preciso entrar de novo toda vez que o painel reinicia

**Causa:** sem `SESSION_SECRET`, o painel sorteia um a cada início.

```bash
sed -i "s|^#*SESSION_SECRET=.*|SESSION_SECRET=$(openssl rand -hex 32)|" .env
docker compose up -d
```

## Aparece "Mostro só títulos que existem nas suas bibliotecas"

Não é defeito. Sua conta não é de administrador no Jellyfin, então o painel esconde a fila e os títulos que ainda não estão nas suas bibliotecas. Para liberar a todos:

```bash
sed -i "s|^#*ARR_ACCESS=.*|ARR_ACCESS=all|" .env
docker compose up -d
```

Antes, leia o que isso muda em [Segurança](seguranca.md#quem-vê-o-quê).

## "Ainda não está no Jellyfin" num título que já chegou

O Sonarr, o Radarr ou o Lidarr já importou o arquivo, mas o Jellyfin ainda não leu a pasta. No Jellyfin, vá em **Painel de Controle > Bibliotecas > Atualizar todas as bibliotecas**.

Se continuar, o Jellyfin provavelmente identificou o título com outro número (TVDB ou TMDB). Corrija em **Identificar**, no menu do título.

## Um disco aparece como "por ouvir", mas já ouvi

O painel conta o que tocou no Jellyfin. O que tocou em outro programa não aparece lá. Clique no ✓ do disco para marcar como ouvido.

## A seção Músicas não aparece

Falta uma biblioteca de músicas no Jellyfin, ou a sua conta não tem acesso a ela: [Mostrar as músicas](instalacao.md#7-mostrar-as-músicas-opcional).

## Disco que está no Jellyfin aparece como ausente

O painel reconhece o disco pelo ID do MusicBrainz, que o Jellyfin lê das etiquetas do arquivo. Sem o ID, ele não arrisca pelo nome.

**Consertar:** grave as etiquetas com o MusicBrainz Picard, ou use **Identificar** no menu do disco, no Jellyfin. Depois atualize a biblioteca.

## Marquei no Jellyfin e o painel não mudou

Espere até 90 segundos: a resposta é reaproveitada por 30 e a tela se atualiza a cada 60. O botão **Atualizar** encurta a espera.

## Muitas tentativas. Espere 5 minutos

Cinco senhas erradas para o mesmo usuário bloqueiam novas tentativas por 5 minutos. Reiniciar o painel zera a contagem: `docker compose restart por-assistir-e-ouvir`.
