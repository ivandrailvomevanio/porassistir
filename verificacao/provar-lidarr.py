#!/usr/bin/env python3
"""Prova o painel contra um Lidarr DE VERDADE, descartável.

O que é      Sobe Lidarr e Jellyfin em containers, cadastra um artista real, importa discos feitos de
             silêncio e passa o mesmo confere_lidarr() do verificar.py.
Por que      O laboratório simula o Lidarr. Se o simulador entendeu mal uma regra, painel e simulador
             podem errar juntos; aqui quem responde é o programa real.
Usar         python3 provar-lidarr.py --imagem ghcr.io/ivandrailvomevanio/por-assistir-e-ouvir:0.4.0
             Exige internet (o Lidarr busca a discografia) e ffmpeg. LIDARR_IMAGE troca a versão testada.
Limites      Duas coisas não dá para obter de um artista qualquer: disco com lançamento futuro (a data de
             dois discos é adiantada no banco do Lidarr descartável) e download em andamento (um
             qBittorrent de mentira anuncia dois).
Como estender  Novo caso = mais uma linha em CASOS.
"""
import argparse, json, os, sqlite3, subprocess, tempfile, threading, time, urllib.error, urllib.request
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import laboratorio as L
import verificar as V

IMAGEM_LIDARR = os.environ.get("LIDARR_IMAGE", "lscr.io/linuxserver/lidarr:latest")
# Qualquer artista com muitos discos serve; este tem vários discos diferentes com o mesmo nome.
ARTISTA = "446ac261-09ae-43f4-a7e1-2c753c0813ce"
CHAVE = "0123456789abcdef" * 2
# (o que provar, faixas que faltam, vai também para o Jellyfin?)
CASOS = [("completo, no Jellyfin", 0, True), ("faltando 2 faixas, no Jellyfin", 2, True), ("completo, fora do Jellyfin", 0, False)]


class Prova(L.Lab):
    def lid(self, metodo, rota, corpo=None):
        r = urllib.request.Request(f"{self.url_lid}/api/v1/{rota}", None if corpo is None else json.dumps(corpo).encode(),
                                   {"X-Api-Key": CHAVE, "Content-Type": "application/json"}, method=metodo)
        with urllib.request.urlopen(r, timeout=90) as x:
            b = x.read()
        return json.loads(b) if b else None

    def liga_lidarr(self):
        self.roda("run", "-d", "--rm", "--name", self.nome + "-lid", "--network", "host", "--memory", "1g", "-e", "PUID=0", "-e", "PGID=0",
                  "-v", f"{self.p}/lid:/config:Z", "-v", f"{self.p}/midia:/midia:z", "-v", f"{self.p}/baixados:/baixados:z", IMAGEM_LIDARR)
        self.espera_lidarr(lambda: self.lid("GET", "system/status"))

    def espera_lidarr(self, f, seg=90):
        fim = time.time() + seg
        while time.time() < fim:
            try:
                r = f()
                if r:
                    return r
            except (OSError, ValueError):
                pass
            time.sleep(1)
        raise SystemExit("o Lidarr não respondeu a tempo")

    def torrents(self):
        """qBittorrent de mentira: só o que o Lidarr pergunta para montar a fila."""
        eu = self
        self.anuncia = []

        class H(BaseHTTPRequestHandler):
            def log_message(self, *a):
                pass

            def do_GET(self):
                r = self.path.split("?")[0].removeprefix("/api/v2/")
                v = {"app/webapiVersion": "2.8.3", "app/version": "v4.4.0", "auth/login": "Ok.",
                     "app/preferences": {"save_path": "/baixados", "max_ratio_enabled": False, "max_seeding_time_enabled": False, "queueing_enabled": False, "dht": True},
                     "torrents/categories": {"lidarr": {"name": "lidarr", "savePath": ""}}, "torrents/info": eu.anuncia}.get(r)
                b = (v if isinstance(v, str) else json.dumps(v)).encode()
                self.send_response(200 if v is not None else 404)
                self.send_header("Content-Type", "text/plain" if isinstance(v, str) else "application/json")
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)

            def do_POST(self):
                self.rfile.read(int(self.headers.get("Content-Length") or 0))
                self.do_GET()
        s = ThreadingHTTPServer(("127.0.0.1", 0), H)
        threading.Thread(target=s.serve_forever, daemon=True).start()
        return s.server_port

    def acervo_lidarr(self):
        porta_lid = L.porta()
        self.url_lid = f"http://127.0.0.1:{porta_lid}"
        for x in ("lid", "midia/musica", "midia/so-lidarr", "baixados"):
            (self.p / x).mkdir(parents=True, exist_ok=True)
        (self.p / "lid/config.xml").write_text(
            f"<Config><Port>{porta_lid}</Port><BindAddress>127.0.0.1</BindAddress><ApiKey>{CHAVE}</ApiKey><AuthenticationMethod>External</AuthenticationMethod>"
            "<UpdateMechanism>Docker</UpdateMechanism><AnalyticsEnabled>False</AnalyticsEnabled></Config>")
        self.liga_lidarr()
        nome = self.lid("GET", "config/naming")
        self.lid("PUT", "config/naming", nome | {"renameTracks": True, "standardTrackFormat": "{Album Title} ({Release Year})/{track:00} - {Track Title}"})
        self.lid("POST", "rootfolder", {"name": "m", "path": "/midia/musica", "defaultMetadataProfileId": 1, "defaultQualityProfileId": 1,
                                        "defaultMonitorOption": "all", "defaultNewItemMonitorOption": "all", "defaultTags": []})
        a = self.lid("GET", f"artist/lookup?term=lidarr:{ARTISTA}")[0]
        self.lid("POST", "artist", a | {"qualityProfileId": 1, "metadataProfileId": 1, "rootFolderPath": "/midia/musica", "monitored": True,
                                        "addOptions": {"monitor": "all", "searchForMissingAlbums": False}})
        ha, fim = 0, time.time() + 120      # a discografia chega aos poucos: espera parar de crescer
        while time.time() < fim:
            n = len(self.lid("GET", "album"))
            if n and n == ha and not [c for c in self.lid("GET", "command") if c["status"] in ("queued", "started")]:
                break
            ha = n
            time.sleep(3)
        discos = sorted(self.lid("GET", "album"), key=lambda d: d["releaseDate"])
        nomes = [d["title"] for d in discos]
        iguais = [d for d in discos if nomes.count(d["title"]) > 1]     # mesmo nome, discos diferentes
        print(f"Lidarr {self.lid('GET', 'system/status')['version']}, {a['artistName']}: {len(discos)} discos, {len(iguais)} com nome repetido", flush=True)
        for d, (caso, falta, no_jf) in zip(iguais, CASOS):
            self.importa(d, falta)
            print(f"  importado: {d['title']} ({d['releaseDate'][:4]}): {caso}", flush=True)
            if not no_jf:                 # o Jellyfin não verá este: a pasta fica fora da biblioteca dele
                self.fora_jf = d
        livres = [d for d in discos if d not in iguais]
        self.futuros, self.baixando = livres[:2], livres[2:4]
        self.adianta(self.futuros)
        p = self.torrents()
        for i, d in enumerate(self.baixando):
            self.anuncia.append({"hash": f"{i + 1:040x}", "name": f"{a['artistName']} - {d['title']} ({d['releaseDate'][:4]}) [FLAC]", "size": 1000, "progress": .25 * (i + 1), "eta": 600,
                                 "state": "downloading", "category": "lidarr", "save_path": "/baixados", "content_path": f"/baixados/t{i}", "ratio": 0, "amount_left": 500})
        esq = next(x for x in self.lid("GET", "downloadclient/schema") if x["implementation"] == "QBittorrent")
        val = {"host": "127.0.0.1", "port": p, "musicCategory": "lidarr"}
        esq["fields"] = [f | ({"value": val[f["name"]]} if f["name"] in val else {}) for f in esq["fields"]]
        self.lid("POST", "downloadclient", esq | {"name": "q", "enable": True})
        self.lid("POST", "command", {"name": "RefreshMonitoredDownloads"})
        self.espera_lidarr(lambda: self.lid("GET", "queue")["totalRecords"] == 2)

    def importa(self, d, falta):
        ed = next(r for r in d["releases"] if r["monitored"])
        faixas = self.lid("GET", f"track?albumId={d['id']}")
        pasta = self.p / f"baixados/d{d['id']}"
        pasta.mkdir()
        arqs = []
        for t in faixas[:len(faixas) - falta]:
            n = f"d{d['id']}-{t['absoluteTrackNumber']:02}.mp3"
            tags = {"title": t["title"], "album": d["title"], "artist": d["artist"]["artistName"], "album_artist": d["artist"]["artistName"], "track": t["absoluteTrackNumber"],
                    "MusicBrainz Album Id": ed["foreignReleaseId"], "MusicBrainz Release Group Id": d["foreignAlbumId"]}
            subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", "5", "-b:a", "8k",
                            *[y for k, v in tags.items() for y in ("-metadata", f"{k}={v}")], str(pasta / n)], check=True)
            arqs.append({"path": f"/baixados/d{d['id']}/{n}", "artistId": d["artistId"], "albumId": d["id"], "albumReleaseId": ed["id"], "trackIds": [t["id"]],
                         "quality": {"quality": {"id": 1}, "revision": {"version": 1, "real": 0}}, "disableReleaseSwitching": True})
        c = self.lid("POST", "command", {"name": "ManualImport", "files": arqs, "importMode": "copy", "replaceExistingFiles": False})
        self.espera_lidarr(lambda: self.lid("GET", f"command/{c['id']}")["status"] == "completed")

    def adianta(self, discos):
        self.roda("stop", "-t", "20", self.nome + "-lid")
        for x in range(30):
            if self.roda("ps", "-a", "--filter", f"name={self.nome}-lid", "--format", "{{.Names}}") == "":
                break
            time.sleep(1)
        with sqlite3.connect(self.p / "lid/lidarr.db") as b:
            for n, d in enumerate(discos):
                b.execute("update Albums set ReleaseDate=? where Id=?", ((datetime.now(timezone.utc) + timedelta(days=1 + 9 * n)).strftime("%Y-%m-%d 00:00:00Z"), d["id"]))
        b.close()
        self.liga_lidarr()

    def midia(self):
        L.SERIES, L.FILMES, L.VOLUME = [], [], 0
        super().midia()
        for x in ("series", "series2", "reservada", "filmes", "filmesreserv", "volume", "musicareserv"):
            (self.p / "midia" / x).mkdir(exist_ok=True)
        self.acervo_lidarr()
        ano = self.fora_jf["releaseDate"][:4]     # some da biblioteca do Jellyfin; o Lidarr continua com o registro do arquivo
        for pasta in (self.p / "midia/musica").rglob(f"*({ano})"):
            pasta.rename(self.p / "midia/so-lidarr" / pasta.name)
        L.DISCOS[:] = [1, 2]                      # quantos discos o Jellyfin tem de achar

    def acervo_arr(self):
        pass    # Sonarr e Radarr ficam vazios: aqui só interessa a música

    def subir_painel(self, *a, **k):
        self.lidarr.url = self.url_lid
        return super().subir_painel(*a, **k)

    def descer(self):
        self.roda("stop", "-t", "3", self.nome + "-lid", check=False)
        super().descer()


if __name__ == "__main__":
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("--imagem", required=True)
    a.add_argument("--manter", action="store_true", help="pausa antes de destruir")
    op = a.parse_args()
    os.environ["CACHE_SECONDS"] = "5"
    L.CHAVE_LIDARR, L.DISCOS, L.SOLTAS, L.ABERTURA, L.FAIXAS = CHAVE, [], [], None, 0
    lab = Prova(tempfile.mkdtemp(prefix="porassistir-lidarr-", dir=L.TEMP), op.imagem)
    try:
        lab.subir()
        fonte = V.Cliente(lab.url_lid, {"X-Api-Key": CHAVE})
        for n in ("chefe", "comum"):
            p, j = V.painel_entra(lab.painel, n, L.SENHA), V.Jellyfin(lab.jf, "v-" + n).entra(n, L.SENHA)
            d = p.get("/api/lidarr")
            V.confere_lidarr(n, fonte, j, d, 14, 14)
            V.confere_musica(n, j, p.get("/api/music"), 14)
            V.anota(n, "os casos preparados aparecem", len(d["arrived"]["items"]) == (3 if n == "chefe" else 2), str(len(d["arrived"]["items"])))
            for b in ("arrived", "downloading", "upcoming"):
                for c in (d.get(b) or {}).get("items", []):
                    print(f"    {b}: {c['name']} - {c['title']} ({c.get('year')}) {c.get('have', 0)}/{c.get('tracks', '?')} {c.get('date', '')[:10]} {c.get('status', '')} {c.get('progress', 0):.0f}% abre no {c['opensIn']}")
            if n == "chefe":
                V.anota(n, "fila e lançamentos preparados", len(d["downloading"]["items"]) == 2 and len(d["upcoming"]["items"]) == 2)
                c, b = p.pede("GET", next(x["poster"] for x in d["arrived"]["items"] if x.get("poster")))
                V.anota(n, "capa de verdade passa pelo servidor", c == 200 and isinstance(b, bytes) and b[:2] == b"\xff\xd8" and len(b) > 5000, f"HTTP {c}")
        if op.manter:
            input(f"No ar: painel {lab.painel}, Lidarr {lab.url_lid} (usuário chefe, senha {L.SENHA}). Enter destrói. ")
    finally:
        lab.descer()
    ruins = [r for r in V.resultados if r["ok"] is False]
    print(f"\n{len(V.resultados) - len(ruins)} de {len(V.resultados)} conferências batem\n" + ("REPROVADO" if ruins else "APROVADO"))
    raise SystemExit(bool(ruins))
