#!/bin/bash
# Prova do "Já vi" (a única escrita do painel) contra um Jellyfin descartável.
# Uso:   ./provar-ja-vi.sh <imagem do painel>        ex.: ./provar-ja-vi.sh por-assistir-e-ouvir:0.3.0
# Sai 0 se APROVADO e 1 se REPROVADO.
# JELLYFIN_IMAGE    versão do Jellyfin; fixa por padrão, para o resultado dizer contra o que foi provado
# CONTAINER_ENGINE  podman ou docker (padrão: o que existir)
# Tudo o que cria tem nome pa-lab-<pid> e é removido no fim.
set -u
PAINEL=${1:?informe a imagem do painel, ex.: por-assistir-e-ouvir:0.3.0}
JF=${JELLYFIN_IMAGE:-docker.io/jellyfin/jellyfin:12.4}
E=${CONTAINER_ENGINE:-$(command -v podman || command -v docker)}; N=pa-lab-$$
echo "painel: $PAINEL | jellyfin: $JF"
D=$(mktemp -d /var/tmp/pa-lab.XXXXXX); 
porta(){ python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])'; }
PJ=$(porta); PP=$(porta); export J=http://127.0.0.1:$PJ P=http://127.0.0.1:$PP   # portas livres: dá para rodar várias ao mesmo tempo
limpa(){ "$E" rm -f $N-jf $N-pa; "$E" network rm $N; rm -rf "$D"; } >/dev/null 2>&1
trap limpa EXIT
"$E" network create $N >/dev/null
mkdir -p "$D/m/Alfa (2019)/Season 01" "$D/f/Filme Um (2001)"
"$E" run --rm --user 0 -v "$D:/w:z" --entrypoint /usr/lib/jellyfin-ffmpeg/ffmpeg "$JF" -v error -f lavfi -i color=c=black:s=160x90:r=5 -t 600 -c:v libx264 -preset ultrafast /w/a.mkv
for e in 1 2 3; do cp $D/a.mkv "$D/m/Alfa (2019)/Season 01/Alfa - S01E0$e.mkv"; done; cp $D/a.mkv "$D/f/Filme Um (2001)/Filme Um (2001).mkv"
"$E" run -d --name $N-jf --network $N --memory 900m -p 127.0.0.1:$PJ:8096 -v "$D/m:/m:ro,z" -v "$D/f:/f:ro,z" "$JF" >/dev/null
"$E" run -d --name $N-pa --network $N -p 127.0.0.1:$PP:8080 -e JELLYFIN_URL=http://$N-jf:8096 -e COOKIE_SECURE=false -e CACHE_SECONDS=30 -e SESSION_SECRET=laboratorio-laboratorio-laboratorio "$PAINEL" >/dev/null
python3 - <<'PY'
import json,os,sys,time,urllib.request as U,urllib.parse,http.cookiejar
J=os.environ["J"];P=os.environ["P"];tok=None
def jf(m,p,b=None):
    h={"Content-Type":"application/json","Authorization":'MediaBrowser Client="lab", Device="lab", DeviceId="lab", Version="1"'+(f', Token="{tok}"' if tok else "")}
    r=U.urlopen(U.Request(J+p,method=m,headers=h,data=json.dumps(b).encode() if b is not None else None),timeout=30).read()
    try: return json.loads(r)
    except Exception: return r
for _ in range(90):
    try: jf("GET","/Startup/Configuration"); break
    except Exception: time.sleep(2)
jf("POST","/Startup/Configuration",{"UICulture":"pt-BR","MetadataCountryCode":"BR","PreferredMetadataLanguage":"pt"}); jf("GET","/Startup/User")
jf("POST","/Startup/User",{"Name":"chefe","Password":"laboratorio"}); jf("POST","/Startup/Complete")
r=jf("POST","/Users/AuthenticateByName",{"Username":"chefe","Pw":"laboratorio"}); tok=r["AccessToken"]; uid=r["User"]["Id"]
# Sem busca na internet: nenhum título real entra e o resultado é sempre o mesmo.
def opt(p,tt): return {"LibraryOptions":{"EnableInternetProviders":False,"PathInfos":[{"Path":p}],"TypeOptions":[{"Type":x,"MetadataFetchers":[],"ImageFetchers":[]} for x in tt]}}
for n,t,p,tt in(("S","tvshows","/m",["Series","Season","Episode"]),("F","movies","/f",["Movie"])): jf("POST",f"/Library/VirtualFolders?name={n}&collectionType={t}&refreshLibrary=false",opt(p,tt))
# Uma leitura só, depois das duas bibliotecas: pedir uma por biblioteca faz a segunda cancelar a primeira.
jf("POST","/Library/Refresh")
def eps(): return sorted(jf("GET",f"/Items?userId={uid}&includeItemTypes=Episode,Movie&recursive=true&enableUserData=true&fields=Path")["Items"],key=lambda i:i["Path"])
for _ in range(60):
    if len(eps())==4 and all(i.get("RunTimeTicks") for i in eps()): break
    time.sleep(2)
E=eps(); print("itens",len(E))
ep=[i for i in E if i["Type"]=="Episode"]; fi=[i for i in E if i["Type"]=="Movie"][0]; sid=ep[0]["SeriesId"]
jf("POST",f"/UserPlayedItems/{ep[0]['Id']}?userId={uid}")
jf("POST",f"/UserItems/{ep[1]['Id']}/UserData?userId={uid}",{"PlaybackPositionTicks":3000000000,"Played":False})
def st(): return [(i["Name"],i["UserData"]["Played"],i["UserData"].get("PlaybackPositionTicks",0)//10**7) for i in eps()]
antes=st(); print("antes ",antes)
op=U.build_opener(U.HTTPCookieProcessor(http.cookiejar.CookieJar()))
def pa(p,b=None):
    return json.loads(op.open(U.Request(P+"/api/"+p,headers={"Content-Type":"application/json"},data=json.dumps(b).encode() if b is not None else None),timeout=30).read())
print("painel",pa("config")["version"],pa("login",{"username":"chefe","password":"laboratorio"}))
v=pa("jellyfin"); s=v["series"]["items"][0]; print("série na tela",s["title"],s["unseen"],"id ok",s["id"]==sid,"| filmes",v["movies"]["total"])
r=pa("seen",{"ids":[s["id"],fi["Id"]]}); print("já vi:",len(r["items"]),"falhas",r["failed"]); print("depois",st())
v=pa("jellyfin"); print("tela logo depois: séries",v["series"]["total"],"filmes",v["movies"]["total"],"episódios",v["unseenEpisodes"])
u=pa("unseen",{"items":r["items"]}); print("desfazer:",len(u["items"]),"falhas",u["failed"]); d=st(); print("volta ",d)
v=pa("jellyfin"); print("tela: séries",v["series"]["total"],"continuar",v["resume"]["total"])
ok=d==antes and all(x[1] for x in st()) is False and len(r["items"])==3
print("APROVADO" if ok else "REPROVADO"); sys.exit(not ok)
PY
