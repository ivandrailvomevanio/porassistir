#!/usr/bin/env python3
"""Laboratório descartável do "Por Assistir e Ouvir": Jellyfin de verdade + Sonarr/Radarr/Lidarr simulados + o painel.

O que é      Sobe tudo em containers locais com mídia de mentira (vídeos de 1 minuto gerados aqui) e
             cria os casos difíceis que uma biblioteca real raramente tem todos juntos.
Por que      Permite marcar visto/não visto, derrubar uma fonte e testar permissões sem tocar em
             nenhum sistema de verdade.
Por que simular o Sonarr, o Radarr e o Lidarr
             Os reais dependem da internet para criar uma série. O simulador responde só às rotas
             usadas e IMITA as regras deles (paginação, filtro por data). A fidelidade ao sistema
             real é conferida pelo modo "real" do verificar.py e, no Lidarr, pelo provar-lidarr.py.
Como estender  Novo caso = uma linha em SERIES/FILMES/DISCOS e, se preciso, em montar_arr() ou montar_lidarr().
Depurar      python3 verificar.py lab --manter   (deixa os containers no ar)
"""
import json, os, shutil, socket, subprocess, threading, time, urllib.parse, urllib.request, uuid
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

AGORA = datetime.now(timezone.utc)
CHAVE_SONARR = "a" * 8 + "5011a44" + "b" * 17   # valores fictícios, procurados depois nas respostas
CHAVE_RADARR = "c" * 8 + "4ada44" + "d" * 18
CHAVE_LIDARR = "e" * 8 + "11da44" + "f" * 18
SENHA = "laboratorio"
# Fora do /tmp: em várias distribuições ele fica na memória, e o Jellyfin não sobe com menos de 2 GB livres.
TEMP = os.environ.get("TMPDIR") or "/var/tmp"
JF_IMAGEM = os.environ.get("JELLYFIN_IMAGE", "docker.io/jellyfin/jellyfin:12.4")

# (pasta, biblioteca, título, ano, tvdb, [(temporada, episódio, fim)])
SERIES = [
    ("Alfa (2019)", "series", "Alfa", 2019, 1001, [(1, 1, 1), (1, 2, 2), (1, 3, 4), (1, 5, 5), (0, 1, 1)]),
    ("Beta (2018)", "series", "Beta", 2018, 1002, [(1, 1, 1), (1, 2, 2)]),              # inteira vista
    ("Repetida (2001)", "series", "Repetida", 2001, 2001, [(1, 1, 1)]),                 # título repetido
    ("Repetida (2020)", "series", "Repetida", 2020, 2002, [(1, 1, 1), (1, 2, 2)]),
    ("Sem Id (2015)", "series", "Sem Id", 2015, None, [(1, 1, 1)]),
    ("Dupla (2017)", "series", "Dupla", 2017, 1005, [(1, 1, 1), (1, 2, 2)]),            # a mesma série em
    ("Dupla (2017)", "series2", "Dupla", 2017, 1005, [(1, 3, 3)]),                      # duas bibliotecas
    ("Reservada (2016)", "reservada", "Reservada", 2016, 1006, [(1, 1, 1)]),            # sem acesso
]
FILMES = [  # (pasta, biblioteca, título, ano, tmdb)
    ("Filme Um (2001)", "filmes", "Filme Um", 2001, 501),
    ("Filme Dois (2002)", "filmes", "Filme Dois", 2002, 502),
    ("Mesmo Nome (1990)", "filmes", "Mesmo Nome", 1990, 503),
    ("Mesmo Nome (2010)", "filmes", "Mesmo Nome", 2010, 504),
    ("Filme Sem Id (2003)", "filmes", "Filme Sem Id", 2003, None),
    ("Filme Reservado (2004)", "filmesreserv", "Filme Reservado", 2004, 505),
]
DISCOS = [  # (pasta, biblioteca, título, artista, grupo de lançamento, edição, faixas)
    ("Mesmo Nome (2001)", "musica", "Mesmo Nome", "Banda Alfa", "grupo-1", "edicao-1", 4),
    ("Mesmo Nome (2011)", "musica", "Mesmo Nome", "Banda Alfa", "grupo-2", "edicao-2", 3),
    ("So Edicao", "musica", "So Edicao", "Banda Beta", None, "edicao-3", 2),                  # arquivo sem o ID do grupo
    ("Coletanea", "musica", "Coletanea", "Vários Artistas", "grupo-4", "edicao-4", 3),        # um artista por faixa
    ("Sem Id Disco", "musica", "Sem Id Disco", "Banda Beta", None, None, 2),
    ("Disco Reservado", "musicareserv", "Disco Reservado", "Banda Gama", "grupo-6", "edicao-6", 2),
    ("So No Jellyfin", "musica", "So No Jellyfin", "Banda Beta", None, None, 3),               # posto à mão: o Lidarr não conhece
]
SO_JELLYFIN = {"So No Jellyfin"}
SOLTAS = [("musica", "Faixa Solta"), ("musica", "Outra Solta"), ("musicareserv", "Solta Reservada")]   # direto na raiz, sem disco
FAIXAS = None                                 # quantas esperar; None = conta por DISCOS e SOLTAS
ABERTURA = ("series", "Alfa (2019)")          # theme.mp3 da série: é áudio, mas não é música
VOLUME = 310  # acima do limite de 300 cartões do painel


def porta():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def iso(d):
    return d.strftime("%Y-%m-%dT%H:%M:%SZ")


def mbid(nome):
    """ID no formato do MusicBrainz: o Jellyfin joga fora, calado, o que não for UUID."""
    return nome and str(uuid.uuid5(uuid.NAMESPACE_URL, nome))


class Arr:
    """Simula um Sonarr ou um Radarr. `fora` faz ele responder 503."""

    def __init__(self, chave):
        self.chave, self.fora, self.escritas = chave, False, []
        self.posteres = {}  # id -> JPEG; só a demonstração preenche
        self.sem_capa = set()
        self.series, self.eps, self.hist, self.fila, self.filmes, self.arquivos = [], [], [], [], [], []
        eu = self

        class H(BaseHTTPRequestHandler):
            def log_message(self, *a):
                pass

            def do_GET(self):
                u = urllib.parse.urlparse(self.path)
                eu.lista = urllib.parse.parse_qs(u.query)
                q = {k: v[0] for k, v in eu.lista.items()}
                q["*"] = eu.lista
                if eu.fora:
                    return self.envia(503, {})
                if self.headers.get("X-Api-Key") != eu.chave:
                    return self.envia(401, {})
                if "/mediacover/" in u.path and int(u.path.split("/")[-2]) in eu.sem_capa:
                    return self.envia(404, {})
                if "/mediacover/" in u.path:
                    self.send_response(200)
                    self.send_header("Content-Type", "image/jpeg")
                    self.end_headers()
                    return self.wfile.write(eu.posteres.get(int(u.path.split("/")[-2]), b"\xff\xd8\xff\xd9"))
                r = eu.responde(u.path, q)
                self.envia(404 if r is None else 200, {} if r is None else r)

            def negar(self):
                eu.escritas.append((self.command, self.path))
                self.envia(405, {})

            do_POST = do_PUT = do_DELETE = negar

            def envia(self, c, v):
                b = json.dumps(v).encode()
                self.send_response(c)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)

        self.http = ThreadingHTTPServer(("127.0.0.1", 0), H)
        self.url = f"http://127.0.0.1:{self.http.server_port}"
        threading.Thread(target=self.http.serve_forever, daemon=True).start()

    def pagina(self, itens, q):
        n, p = int(q.get("pageSize", 10)), int(q.get("page", 1))
        return {"page": p, "pageSize": n, "totalRecords": len(itens), "records": itens[(p - 1) * n:p * n]}

    def responde(self, rota, q):
        agora = iso(datetime.now(timezone.utc))
        r = rota.removeprefix("/api/v3/")
        if r == "series":
            return self.series
        if r == "movie":
            return self.filmes
        if r == "episode":
            return [e for e in self.eps if e["seriesId"] == int(q["seriesId"])]
        if r == "episodefile":
            return [a for a in self.arquivos if a["seriesId"] == int(q["seriesId"])]
        if r == "queue":
            return self.pagina(self.fila, q)
        if r in ("history", "history/since"):
            h = sorted(self.hist, key=lambda x: x["date"], reverse=True)
            tipo = q.get("eventType")
            if tipo:
                h = [x for x in h if tipo in (x["eventType"], "3")]
            if r == "history":
                return self.pagina(h, q)
            return [x for x in h if x["date"] >= q["date"]]
        if r == "wanted/missing":
            mon = {s["id"] for s in self.series if s["monitored"]}
            f = [e for e in self.eps if not e["hasFile"] and e["monitored"] and e["seriesId"] in mon
                 and e.get("airDateUtc") and e["airDateUtc"] < agora]
            return self.pagina(sorted(f, key=lambda e: e["airDateUtc"], reverse=True), q)
        if r == "calendar":
            mon = {s["id"] for s in self.series if s["monitored"]}
            return [e for e in self.eps if e["monitored"] and e["seriesId"] in mon
                    and e.get("airDateUtc") and q["start"] <= e["airDateUtc"] <= q["end"]]
        return None


class Lidarr(Arr):
    """Simula a API v1 do Lidarr, com as regras dele observadas num de verdade (3.1.6)."""

    def __init__(self, chave):
        super().__init__(chave)
        self.discos, self.vazio, self.inteira = [], False, 0

    def responde(self, rota, q):
        agora = iso(datetime.now(timezone.utc))
        r = rota.removeprefix("/api/v1/")
        discos = [] if self.vazio else self.discos
        mon = [d for d in discos if d["monitored"] and d["artist"]["monitored"] and d.get("releaseDate")]
        if r == "album":
            ids = {int(x) for x in q["*"].get("albumIds", [])}
            return [d for d in discos if not ids or d["id"] in ids]
        if r == "trackfile":
            return [{"id": n} for d in discos if d["id"] == int(q["albumId"]) for n in range(d["statistics"]["trackFileCount"])]
        if r in ("history", "history/since"):
            h = [] if self.vazio else sorted(self.hist, key=lambda x: x["date"], reverse=True)
            if q.get("eventType"):
                h = [x for x in h if q["eventType"] in (x["eventType"], "3")]
            return self.pagina(h, q) if r == "history" else [x for x in h if x["date"] >= q["date"]]
        if r == "queue":
            return self.pagina([] if self.vazio else self.fila, q)
        if r == "wanted/missing":
            f = [d for d in mon if d["releaseDate"] <= agora and d["statistics"]["trackFileCount"] < d["statistics"]["trackCount"]]
            return self.pagina(sorted(f, key=lambda d: d["releaseDate"], reverse=True), q)
        if r == "calendar":
            return [d for d in mon if q["start"] <= d["releaseDate"] <= q["end"]]
        return None


def montar_lidarr(lid):
    def disco(titulo, artista, grupo, edicao, tem, faixas, lancado, dias=None, monitorado=True, capa=True, artista_mon=True):
        i = len(lid.discos) + 1
        dia = (AGORA + timedelta(days=lancado)).strftime("%Y-%m-%dT00:00:00Z")
        d = {"id": i, "title": titulo, "foreignAlbumId": mbid(grupo), "releaseDate": dia, "monitored": monitorado,
             "artist": {"artistName": artista, "monitored": artista_mon}, "statistics": {"trackFileCount": tem, "trackCount": faixas},
             "releases": [{"foreignReleaseId": mbid(f"{edicao}-outra")}, {"foreignReleaseId": mbid(edicao)}], "images": [{"coverType": "cover"}] if capa else []}
        if not capa:
            lid.sem_capa.add(i)
        lid.discos.append(d)
        for n in range(tem if dias is not None else 0):    # um registro por faixa, com minutos de diferença
            lid.hist.append({"id": len(lid.hist) + 1, "albumId": i, "eventType": "trackFileImported",
                             "date": iso(AGORA - timedelta(days=dias) + timedelta(minutes=n))})
        return d

    for n, (_, _, titulo, artista, grupo, edicao, faixas) in enumerate(d for d in DISCOS if d[2] not in SO_JELLYFIN):
        disco(titulo, artista, grupo or f"grupo-lid-{n}", edicao or f"edicao-lid-{n}", faixas, faixas, -400, n + 1, capa=titulo != "So Edicao")
    disco("Mesmo Nome", "Banda Alfa", "grupo-homonimo", "edicao-homonima", 5, 5, -800, 2)   # mesmo nome, outro disco: não está no Jellyfin
    disco("Incompleto", "Banda Delta", "grupo-20", "edicao-20", 7, 9, -30, 4)               # chegou, faltam 2 faixas
    disco("Chegou Faz Tempo", "Banda Delta", "grupo-21", "edicao-21", 6, 6, -900, 60)
    apagado = disco("Apagado", "Banda Delta", "grupo-22", "edicao-22", 3, 3, -900, 1)
    apagado["statistics"]["trackFileCount"], apagado["monitored"] = 0, False
    disco("Sai Hoje", "Banda Delta", "grupo-23", "edicao-23", 0, 8, 0)
    disco("Sai Amanha", "Banda Delta", "grupo-24", "edicao-24", 0, 8, 1)
    disco("Sai em 13 Dias", "Banda Delta", "grupo-25", "edicao-25", 0, 8, 13)
    disco("Sai em 40 Dias", "Banda Delta", "grupo-26", "edicao-26", 0, 8, 40)
    disco("Nao Monitorado", "Banda Delta", "grupo-27", "edicao-27", 0, 8, -10, monitorado=False)
    disco("Artista Nao Monitorado", "Banda Ex", "grupo-28", "edicao-28", 0, 8, -10, artista_mon=False)
    grandes = [disco(f"Volume {n:03}", "Banda Grande", f"grupo-v{n}", f"edicao-v{n}", 0, 10, -1000 - n) for n in range(VOLUME)]

    def baixa(i, d, estado="downloading"):
        return {"id": i, "albumId": d["id"], "album": {k: v for k, v in d.items() if k != "artist"}, "artist": d["artist"], "size": 100.0, "sizeleft": 30.0,
                "timeleft": "00:20:00", "status": "downloading", "trackedDownloadState": estado, "trackedDownloadStatus": "ok", "downloadId": f"M{i}"}
    lid.fila = [baixa(i + 1, d) for i, d in enumerate(grandes[:120])]
    if grandes:
        lid.fila += [baixa(900, grandes[0]), baixa(901, grandes[200], "importFailed")]      # o mesmo disco em dois downloads; um travado


def montar_arr(sonarr, radarr):
    """Mesmo acervo do Jellyfin visto pelo Sonarr/Radarr, mais o que só eles sabem."""
    vistos, sid, eid = {}, 0, 0

    def ep(serie, t, n, arquivo, ar, tvdb, monitorado=True):
        nonlocal eid
        eid += 1
        e = {"id": eid, "seriesId": serie["id"], "tvdbId": tvdb, "seasonNumber": t, "episodeNumber": n,
             "title": f"Episódio {n}", "airDateUtc": iso(ar), "hasFile": arquivo, "monitored": monitorado}
        sonarr.eps.append(e)
        return e

    def chegou(e, dias):
        d = iso(AGORA - timedelta(days=dias))
        sonarr.hist.append({"id": len(sonarr.hist) + 1, "seriesId": e["seriesId"], "episodeId": e["id"],
                            "date": d, "eventType": "downloadFolderImported", "episode": e})
        sonarr.arquivos.append({"id": e["id"], "seriesId": e["seriesId"], "dateAdded": d})

    def serie(titulo, ano, tvdb, monitorada=True):
        nonlocal sid
        sid += 1
        s = {"id": sid, "title": titulo, "titleSlug": f"{titulo.lower().replace(' ', '-')}-{ano}", "year": ano,
             "tvdbId": tvdb, "tmdbId": 0, "imdbId": "", "monitored": monitorada}
        sonarr.series.append(s)
        return s

    for _, _, titulo, ano, tvdb, eps in SERIES:
        s = vistos.get((titulo, ano)) or serie(titulo, ano, tvdb or 3001)
        vistos[(titulo, ano)] = s
        for t, a, b in eps:
            for n in range(a, b + 1):
                # Metade sem ID de episódio igual ao do Jellyfin: obriga o painel a usar o número.
                chegou(ep(s, t, n, True, AGORA - timedelta(days=30), s["tvdbId"] * 1000 + t * 100 + n), n)
    alfa = vistos[("Alfa", 2019)]
    chegou(ep(alfa, 1, 6, True, AGORA - timedelta(days=2), 999106), 1)      # importado, ausente no Jellyfin
    antigo = ep(alfa, 1, 7, True, AGORA - timedelta(days=90), 999107)
    chegou(antigo, 60)                                                       # fora da janela
    nova = serie("Nova Fora", 2024, 1010)                                    # série toda ausente no Jellyfin
    chegou(ep(nova, 1, 1, True, AGORA - timedelta(days=3), 1010101), 2)
    ep(nova, 1, 2, False, AGORA - timedelta(days=1), 1010102)                # já exibido, sem arquivo
    ep(nova, 1, 3, False, AGORA - timedelta(days=1), 1010103, False)         # não monitorado: não conta
    ep(nova, 1, 4, False, AGORA + timedelta(hours=1), 1010104)               # próximos
    ep(nova, 1, 5, False, AGORA + timedelta(days=13), 1010105)
    ep(nova, 1, 6, False, AGORA + timedelta(days=40), 1010106)               # longe demais
    parada = serie("Nao Monitorada", 2010, 1011, False)
    ep(parada, 1, 1, False, AGORA - timedelta(days=5), 1011101)              # série não monitorada
    grande = serie("Volume", 2012, 1012)
    for n in range(1, VOLUME + 1):                                           # lista cortada por limite
        ep(grande, 1, n, False, AGORA - timedelta(days=400 - n), 1012000 + n)
    fila = [e for e in sonarr.eps if e["seriesId"] == grande["id"]]

    def baixa(e, i, download, estado="downloading"):
        return {"id": i, "seriesId": e["seriesId"], "episodeId": e["id"], "seasonNumber": e["seasonNumber"],
                "episode": e, "size": 100.0, "sizeleft": 40.0, "timeleft": "01:02:03", "status": estado,
                "trackedDownloadState": "downloading", "trackedDownloadStatus": "ok", "downloadId": download}
    sonarr.fila = [baixa(e, i, "TEMPORADA" if i < 5 else f"D{i}") for i, e in enumerate(fila[:210])]

    mid = 0

    def filme(titulo, ano, tmdb, dias=None, monitorado=True, saiu=True):
        nonlocal mid
        mid += 1
        m = {"id": mid, "title": titulo, "year": ano, "tmdbId": tmdb, "imdbId": "", "hasFile": dias is not None,
             "monitored": monitorado, "isAvailable": saiu}
        if dias is not None:
            m["movieFile"] = {"dateAdded": iso(AGORA - timedelta(days=dias))}
        radarr.filmes.append(m)
        return m

    for i, (_, _, titulo, ano, tmdb) in enumerate(FILMES):
        filme(titulo, ano, tmdb or 590, i + 1)
    filme("Filme Antigo", 1980, 591, 60)
    filme("Filme So No Radarr", 2025, 592, 2)
    filme("Filme Faltando", 2023, 593)
    filme("Filme Futuro", 2027, 594, saiu=False)
    filme("Filme Ignorado", 2022, 595, monitorado=False)
    f = filme("Filme Baixando", 2024, 596)
    radarr.fila = [{"id": 1, "movieId": f["id"], "size": 100.0, "sizeleft": 75.0, "timeleft": "00:10:00",
                    "status": "downloading", "trackedDownloadState": "downloading", "trackedDownloadStatus": "ok",
                    "downloadId": "F1"}]


class Lab:
    ADMIN = "chefe"

    def __init__(self, pasta, imagem, log=print):
        self.p, self.imagem, self.log = Path(pasta), imagem, log
        self.nome = f"porassistir-lab-{os.getpid()}"
        self.motor = os.environ.get("CONTAINER_ENGINE") or shutil.which("podman") or "docker"
        self.jf = f"http://127.0.0.1:{porta()}"
        self.painel = f"http://127.0.0.1:{porta()}"

    def roda(self, *a, **k):
        return subprocess.run([self.motor, *a], check=k.pop("check", True), capture_output=True, text=True, **k).stdout.strip()

    def api(self, metodo, rota, corpo=None, token=None):
        h = {"Authorization": 'MediaBrowser Client="lab", Device="lab", DeviceId="lab", Version="1"'
             + (f', Token="{token}"' if token else ""), "Content-Type": "application/json"}
        d = None if corpo is None else json.dumps(corpo).encode()
        with urllib.request.urlopen(urllib.request.Request(self.jf + rota, d, h, method=metodo), timeout=30) as r:
            b = r.read()
        return json.loads(b) if b else None

    def midia(self):
        base = self.p / "midia"
        base.mkdir(parents=True)
        v = self.p / "v.mp4"
        subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=gray:s=64x36:r=1:d=600", "-c:v", "libx264",
                        "-preset", "ultrafast", str(v)], check=True)

        def video(arq):
            arq.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(v, arq)
        for pasta, bib, titulo, ano, tvdb, eps in SERIES:
            d = base / bib / pasta
            d.mkdir(parents=True)
            uid = f'<uniqueid type="tvdb" default="true">{tvdb}</uniqueid>' if tvdb else ""
            (d / "tvshow.nfo").write_text(f"<tvshow><title>{titulo}</title><year>{ano}</year>{uid}</tvshow>")
            for t, a, b in eps:
                n = f"{titulo} S{t:02}E{a:02}" + (f"-E{b:02}" if b > a else "")
                sub = d / ("Specials" if t == 0 else f"Season {t:02}")
                video(sub / f"{n}.mp4")
                # Só episódios ímpares levam o ID do episódio; os pares dependem do número.
                e = f'<uniqueid type="tvdb" default="true">{tvdb * 1000 + t * 100 + a}</uniqueid>' if tvdb and a % 2 else ""
                (sub / f"{n}.nfo").write_text("".join(
                    f"<episodedetails><title>Episodio {x}</title><season>{t}</season><episode>{x}</episode>{e if x == a else ''}</episodedetails>\n"
                    for x in range(a, b + 1)))
        filmes = FILMES + [(f"Volume {i:03} (2000)", "volume", f"Volume {i:03}", 2000, 9000 + i) for i in range(VOLUME)]
        for pasta, bib, titulo, ano, tmdb in filmes:
            video(base / bib / pasta / f"{pasta}.mp4")
            uid = f'<uniqueid type="tmdb" default="true">{tmdb}</uniqueid>' if tmdb else ""
            (base / bib / pasta / "movie.nfo").write_text(f"<movie><title>{titulo}</title><year>{ano}</year>{uid}</movie>")

        for pasta, bib, titulo, artista, grupo, edicao, faixas in DISCOS:
            d = base / bib / pasta
            d.mkdir(parents=True)
            for n in range(1, faixas + 1):
                tags = {"title": f"Faixa {n}", "album": titulo, "album_artist": artista, "track": f"{n}/{faixas}",
                        "artist": f"Convidado {n}" if artista.startswith("Vários") else artista,
                        "MusicBrainz Release Group Id": mbid(grupo), "MusicBrainz Album Id": mbid(edicao)}
                subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", "5", "-b:a", "8k",
                                *[y for k, v in tags.items() if v for y in ("-metadata", f"{k}={v}")], str(d / f"{n:02}.mp3")], check=True)

        def faixa(arq, titulo):
            subprocess.run(["ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", "5", "-b:a", "8k",
                            "-metadata", f"title={titulo}", "-metadata", "artist=Alguem", str(arq)], check=True)
        for bib, titulo in SOLTAS:
            faixa(base / bib / f"{titulo}.mp3", titulo)
        if ABERTURA:
            faixa(base / ABERTURA[0] / ABERTURA[1] / "theme.mp3", "Abertura")

    def subir(self):
        self.midia()
        self.sonarr, self.radarr, self.lidarr = Arr(CHAVE_SONARR), Arr(CHAVE_RADARR), Lidarr(CHAVE_LIDARR)
        self.acervo_arr()
        for x in ("config", "cache"):
            (self.p / x).mkdir()
        self.roda("run", "-d", "--rm", "--name", self.nome + "-jf", "-p", self.jf.removeprefix("http://") + ":8096",
                  "--memory", "2g", "-v", f"{self.p}/config:/config:Z", "-v", f"{self.p}/cache:/cache:Z",
                  "-v", f"{self.p}/midia:/midia:ro,z", JF_IMAGEM)
        self.preparar_jellyfin()
        self.subir_painel()

    def acervo_arr(self):
        montar_arr(self.sonarr, self.radarr)
        montar_lidarr(self.lidarr)

    def subir_painel(self, imagem=None, nome="-painel", musica=True):
        """Devolve o endereço. Sem música, é a instalação de quem não usa o Lidarr."""
        url = self.painel if nome == "-painel" else f"http://127.0.0.1:{porta()}"
        # Rede do host: o painel alcança os simuladores, que só escutam em 127.0.0.1.
        amb = {"LISTEN": url.removeprefix("http://"), "JELLYFIN_URL": self.jf, "SONARR_URL": self.sonarr.url,
               "RADARR_URL": self.radarr.url, "SONARR_API_KEY": CHAVE_SONARR, "RADARR_API_KEY": CHAVE_RADARR,
               "COOKIE_SECURE": "false", "CACHE_SECONDS": "5"}  # cache curto só para o teste não demorar
        if musica:
            amb |= {"LIDARR_URL": self.lidarr.url, "LIDARR_API_KEY": CHAVE_LIDARR}
        self.roda("run", "-d", "--rm", "--name", self.nome + nome, "--network", "host", "--read-only",
                  "--memory", "64m", *[y for k, v in amb.items() for y in ("-e", f"{k}={v}")], imagem or self.imagem)
        self.espera(url + "/healthz")
        return url

    def espera(self, url, seg=60):
        fim = time.time() + seg
        while time.time() < fim:
            try:
                with urllib.request.urlopen(url, timeout=3) as r:
                    if r.status == 200:
                        return
            except OSError:
                pass
            time.sleep(0.5)
        raise SystemExit(f"não respondeu a tempo: {url}")

    def preparar_jellyfin(self):
        self.espera(self.jf + "/Startup/Configuration")
        self.api("POST", "/Startup/Configuration", {"UICulture": "pt-BR", "MetadataCountryCode": "BR", "PreferredMetadataLanguage": "pt"})
        self.api("GET", "/Startup/User")
        self.api("POST", "/Startup/User", {"Name": self.ADMIN, "Password": SENHA})
        self.api("POST", "/Startup/Complete")
        r = self.api("POST", "/Users/AuthenticateByName", {"Username": self.ADMIN, "Pw": SENHA})
        self.admin, self.admin_id = r["AccessToken"], r["User"]["Id"]
        # Sem busca na internet: os dados vêm só dos arquivos .nfo, e o resultado é sempre o mesmo.
        for nome, tipo in [("series", "tvshows"), ("series2", "tvshows"), ("reservada", "tvshows"),
                           ("filmes", "movies"), ("filmesreserv", "movies"), ("volume", "movies"),
                           ("musica", "music"), ("musicareserv", "music")]:
            tipos = {"tvshows": ["Series", "Season", "Episode"], "movies": ["Movie"], "music": ["MusicAlbum", "MusicArtist", "Audio"]}[tipo]
            op = {"EnableInternetProviders": False, "PathInfos": [{"Path": f"/midia/{nome}"}],
                  "EnableRealtimeMonitor": False, "SaveLocalMetadata": False,
                  "TypeOptions": [{"Type": t, "MetadataFetchers": [], "ImageFetchers": []} for t in tipos]}
            self.api("POST", f"/Library/VirtualFolders?name={nome}&collectionType={tipo}&refreshLibrary=false", {"LibraryOptions": op}, self.admin)
        self.api("POST", "/Library/Refresh", token=self.admin)
        eps = sum(len(s[5]) for s in SERIES)
        alvo, fim = (eps, len(FILMES) + VOLUME, len(DISCOS), FAIXAS if FAIXAS is not None else sum(d[6] for d in DISCOS) + len(SOLTAS)), time.time() + 180
        while True:
            c = self.api("GET", "/Items/Counts", token=self.admin)
            if (c["EpisodeCount"], c["MovieCount"], c["AlbumCount"]) == alvo[:3] and c["SongCount"] >= alvo[3]:
                break
            if time.time() > fim:
                raise SystemExit(f"Jellyfin não leu o acervo: {c} (esperado {alvo})")
            time.sleep(1)
        while any(t["Key"] == "RefreshLibrary" and t["State"] != "Idle" for t in self.api("GET", "/ScheduledTasks", token=self.admin)):
            time.sleep(1)
        ids = {v["Name"]: v["ItemId"] for v in self.api("GET", "/Library/VirtualFolders", token=self.admin)}
        self.usuarios = {}
        for nome, bibs in [("comum", ["series", "series2", "filmes", "musica"]), ("outro", ["reservada", "filmesreserv"]), ("volume", ["volume"])]:
            u = self.api("POST", "/Users/New", {"Name": nome, "Password": SENHA}, self.admin)
            pol = u["Policy"] | {"EnableAllFolders": False, "EnabledFolders": [ids[b] for b in bibs]}
            self.api("POST", f"/Users/{u['Id']}/Policy", pol, self.admin)
            self.usuarios[nome] = u["Id"]

    def descer(self):
        for x in ("-painel", "-antes", "-sem", "-jf"):
            self.roda("stop", "-t", "3", self.nome + x, check=False)
        # Os arquivos do Jellyfin pertencem a um usuário interno do container.
        if "podman" in self.motor:
            self.roda("unshare", "rm", "-rf", str(self.p), check=False)
        else:
            self.roda("run", "--rm", "--user", "0", "-v", f"{self.p}:/w", "--entrypoint", "rm", JF_IMAGEM, "-rf", "/w/config", "/w/cache", check=False)
            shutil.rmtree(self.p, ignore_errors=True)
