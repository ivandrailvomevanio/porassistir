#!/usr/bin/env python3
"""Capturas da documentação com um acervo inventado.

O que é      Sobe o mesmo laboratório do verificar.py com títulos e pôsteres criados aqui, abre o painel no
             Chrome e grava as imagens usadas em docs/img/.
Por que      Captura de uma biblioteca de verdade expõe o que a pessoa assiste e usa pôster com direito autoral.
Usar         python3 demonstracao.py --imagem por-assistir-e-ouvir:0.4.0 --saida ../docs/img
             Exige o mesmo que `verificar.py lab --tela` (ffmpeg, node, Chrome, playwright-core em PLAYWRIGHT_DIR).
Como estender  Nova série ou filme = uma linha em ACERVO_S ou ACERVO_F; o desenho do pôster é escolhido pelo nome.
Depurar      --manter deixa tudo no ar até apertar Enter.
"""
import argparse, os, subprocess, tempfile
from datetime import datetime, timedelta, timezone
from pathlib import Path
import laboratorio as L

AQUI = Path(__file__).resolve().parent
# (português, inglês, ano, desenho, episódios, vistos, (episódio pela metade, % ) ou None, chegou há N dias por episódio)
ACERVO_S = [
    ("Farol de Vidro", "The Glass Lighthouse", 2025, "farol", 8, 4, (5, 62), {6: 3, 7: 1, 8: 0}),
    ("Os Cartógrafos do Sal", "Salt Cartographers", 2024, "dunas", 6, 2, None, {5: 5, 6: 2}),
    ("Estação Bruma", "Mist Station", 2026, "trem", 10, 0, None, {9: 4, 10: 2}),
    ("Maré Invertida", "Inverted Tide", 2023, "mar", 6, 3, None, {6: 6}),
    ("O Arquivo Lobo", "The Lobo File", 2025, "torres", 5, 1, None, {}),
    ("Jardim das Antenas", "Antenna Garden", 2026, "antenas", 4, 0, None, {3: 1, 4: 0}),
]
# (português, inglês, ano, desenho, chegou há N dias, visto)
ACERVO_F = [
    ("O Relojoeiro da Neblina", "The Fog Clockmaker", 2025, "relogio", 0, False),
    ("Três Luas em Arapuá", "Three Moons over Arapua", 2024, "luas", 2, False),
    ("A Casa que Andava", "The Walking House", 2026, "casa", 3, False),
    ("Inventário de Nuvens", "An Inventory of Clouds", 2022, "nuvens", 6, False),
    ("O Último Bonde Azul", "The Last Blue Tram", 2021, "trem", 40, False),
    ("Montanha Emprestada", "Borrowed Mountain", 2023, "montes", 50, False),
]
SO_ARR_S = ("Órbita Baixa", "Low Orbit", 2026, "orbita")          # ainda baixando
SO_ARR_F = ("Carta para o Vulcão", "Letter to the Volcano", 2026, "vulcao")
FALTA_F = ("O Peso da Chuva", "The Weight of Rain", 2027, "nuvens")

# (português, inglês, artista em português, artista em inglês, ano, desenho, chegou há N dias, faixas)
ACERVO_M = [
    ("Marola de Vidro", "Glass Swell", "Os Barqueiros", "The Ferrymen", 2026, "mar", 0, 11),
    ("Quintal Elétrico", "Electric Backyard", "Trio Calçada", "Sidewalk Trio", 2025, "antenas", 1, 9),
    ("Noite de Papelão", "Cardboard Night", "Dona Névoa", "Lady Mist", 2024, "torres", 3, 12),
    ("Quilômetro Zero", "Kilometre Zero", "Os Barqueiros", "The Ferrymen", 2022, "montes", 6, 10),
]
SO_ARR_M = ("Relâmpago Manso", "Gentle Lightning", "Dona Névoa", "Lady Mist", 2026, "vulcao")   # baixando
FUTURO_M = [("Cartas de Feltro", "Felt Letters", "Trio Calçada", "Sidewalk Trio", 2027, "luas", 4), ("Hora do Orvalho", "Dew Hour", "Banda Farolete", "Flashlight Band", 2027, "nuvens", 9)]
FALTA_M = ("Antes do Apito", "Before the Whistle", "Banda Farolete", "Flashlight Band", 2023, "trem")


def cena(tipo, c):
    """Desenho simples em SVG (400x600). c = quatro cores: céu de cima, céu de baixo, forma, luz."""
    a, b, f, l = c
    sol = f'<circle cx="200" cy="210" r="70" fill="{l}"/>'
    onda = lambda y, o: f'<path d="M0 {y} Q50 {y-26} 100 {y} T200 {y} T300 {y} T400 {y} V600 H0Z" fill="{f}" opacity="{o}"/>'
    d = {
        "farol": f'<path d="M200 170 L400 90 V250Z" fill="{l}" opacity=".45"/><path d="M175 430 L185 190 H215 L225 430Z" fill="{l}"/><rect x="180" y="160" width="40" height="30" fill="{f}"/>' + onda(430, 1),
        "dunas": sol + f'<path d="M0 400 Q150 290 400 420 V600 H0Z" fill="{f}" opacity=".6"/><path d="M0 460 Q240 360 400 470 V600 H0Z" fill="{f}"/>',
        "trem": f'<circle cx="300" cy="150" r="40" fill="{l}" opacity=".8"/><rect x="60" y="300" width="280" height="110" rx="22" fill="{f}"/>' + "".join(f'<rect x="{x}" y="325" width="46" height="38" rx="6" fill="{l}"/>' for x in (84, 146, 208, 270)) + f'<path d="M0 425 H400" stroke="{f}" stroke-width="8"/>',
        "mar": sol + onda(300, .4) + onda(360, .6) + onda(420, 1),
        "torres": "".join(f'<rect x="{x}" y="{y}" width="58" height="{600-y}" fill="{f}" opacity="{o}"/>' for x, y, o in ((20, 280, .6), (90, 200, .9), (160, 320, .7), (230, 170, 1), (300, 260, .8))) + f'<circle cx="259" cy="140" r="14" fill="{l}"/>',
        "antenas": "".join(f'<path d="M{x} 460 V{y} M{x-32} {y+50} L{x} {y} L{x+32} {y+50}" stroke="{f}" stroke-width="9" fill="none"/><circle cx="{x}" cy="{y}" r="9" fill="{l}"/>' for x, y in ((80, 250), (200, 170), (320, 280))) + f'<rect y="455" width="400" height="145" fill="{f}"/>',
        "relogio": f'<circle cx="200" cy="250" r="125" fill="none" stroke="{l}" stroke-width="14"/><path d="M200 250 V165 M200 250 L262 285" stroke="{l}" stroke-width="12" stroke-linecap="round"/>' + onda(420, .7),
        "luas": "".join(f'<circle cx="{x}" cy="{y}" r="{r}" fill="{l}" opacity="{o}"/>' for x, y, r, o in ((110, 150, 34, .7), (210, 220, 58, 1), (320, 130, 24, .5))) + f'<path d="M0 420 L120 330 L220 400 L330 310 L400 370 V600 H0Z" fill="{f}"/>',
        "casa": f'<path d="M110 270 L200 180 L290 270 V370 H110Z" fill="{f}"/><rect x="180" y="300" width="40" height="42" fill="{l}"/><path d="M140 370 L120 455 H95 M255 370 L285 455 H310" stroke="{f}" stroke-width="12" fill="none"/>',
        "nuvens": "".join(f'<g fill="{l}" opacity="{o}"><circle cx="{x}" cy="{y}" r="38"/><circle cx="{x+48}" cy="{y-14}" r="48"/><circle cx="{x+100}" cy="{y}" r="36"/></g>' for x, y, o in ((60, 170, .9), (190, 280, .6), (50, 390, .4))),
        "montes": sol + f'<path d="M0 440 L130 230 L230 390 L300 290 L400 440 V600 H0Z" fill="{f}"/>',
        "orbita": f'<circle cx="200" cy="280" r="80" fill="{f}"/><ellipse cx="200" cy="280" rx="165" ry="48" fill="none" stroke="{l}" stroke-width="8" transform="rotate(-20 200 280)"/><circle cx="352" cy="222" r="13" fill="{l}"/>',
        "vulcao": f'<path d="M40 460 L160 230 H240 L360 460Z" fill="{f}"/><path d="M165 232 Q200 90 235 232Z" fill="{l}"/><rect y="455" width="400" height="145" fill="{f}"/>',
    }[tipo]
    return f'<defs><linearGradient id="g" x2="0" y2="1"><stop stop-color="{a}"/><stop offset="1" stop-color="{b}"/></linearGradient></defs><rect width="400" height="600" fill="url(#g)"/>{d}'


CORES = [("#0b2545", "#1f6f8b", "#071a30", "#ffd166"), ("#7a2e1d", "#e09f3e", "#40150d", "#fff3b0"), ("#26324a", "#7d8ca3", "#141b2b", "#f4d58d"),
         ("#134e4a", "#5eead4", "#062925", "#fef3c7"), ("#3b0a45", "#b5446e", "#1c0522", "#ffb4a2"), ("#1b4332", "#95d5b2", "#081c15", "#ffe5a5"),
         ("#2b2d42", "#8d99ae", "#14151f", "#edf2f4"), ("#1a1446", "#6d5ae6", "#0c0826", "#ffe8d6"), ("#5f0f40", "#fb8b24", "#270419", "#ffe3b3"),
         ("#1d4e89", "#a9d6e5", "#0c2747", "#ffffff"), ("#012a4a", "#2a9d8f", "#001524", "#e9f5db"), ("#432818", "#dda15e", "#1f110a", "#fefae0"),
         ("#10002b", "#7b2cbf", "#240046", "#ffd6ff"), ("#370617", "#dc2f02", "#160208", "#ffba08"), ("#33415c", "#979dac", "#001233", "#caf0f8")]


def posteres(pasta, ig):
    todos = [(x[ig], x[3]) for x in ACERVO_S + ACERVO_F + [SO_ARR_S, SO_ARR_F, FALTA_F]]
    for n, (t, tipo) in enumerate(todos):
        pal, linhas = t.split(), [""]
        for p in pal:
            if len(linhas[-1]) + len(p) > 13 and linhas[-1]:
                linhas.append("")
            linhas[-1] += (" " if linhas[-1] else "") + p
        y = 562 - 40 * (len(linhas) - 1)
        txt = "".join(f'<text x="200" y="{y + 40 * i}" font-family="Noto Sans" font-weight="700" font-size="36" fill="#fff" text-anchor="middle">{s}</text>' for i, s in enumerate(linhas))
        (pasta / f"{t}.svg").write_text(f'<svg xmlns="http://www.w3.org/2000/svg" width="400" height="600">{cena(tipo, CORES[n % len(CORES)])}{txt}</svg>')
    for n, x in enumerate(ACERVO_M + [SO_ARR_M, *FUTURO_M, FALTA_M]):   # capa quadrada: o miolo do mesmo desenho
        t = x[ig]
        txt = f'<text x="24" y="452" font-family="Noto Sans" font-weight="700" font-size="34" fill="#fff">{t}</text><text x="24" y="482" font-family="Noto Sans" font-size="22" fill="#fff">{x[2 + ig]}</text>'
        (pasta / f"{t}.svg").write_text(f'<svg xmlns="http://www.w3.org/2000/svg" width="500" height="500" viewBox="0 100 400 400">{cena(x[5], CORES[(n * 4 + 1) % len(CORES)])}{txt}</svg>')
    subprocess.run(["node", str(AQUI / "capturas.mjs"), "posteres", str(pasta)], check=True)


class Demo(L.Lab):
    ADMIN = "ana"

    def __init__(self, pasta, imagem, ig):
        super().__init__(pasta, imagem)
        self.ig = ig
        L.VOLUME, L.SOLTAS, L.ABERTURA = 0, [], None
        L.DISCOS = [(m[ig], "musica", m[ig], m[2 + ig], f"demo-{i}", f"demo-ed-{i}", m[7]) for i, m in enumerate(ACERVO_M)]
        L.SERIES = [(f"{s[ig]} ({s[2]})", "series", s[ig], s[2], 100 + i, [(1, e, e) for e in range(1, s[4] + 1)]) for i, s in enumerate(ACERVO_S)]
        L.FILMES = [(f"{f[ig]} ({f[2]})", "filmes", f[ig], f[2], 200 + i) for i, f in enumerate(ACERVO_F)]

    def midia(self):
        super().midia()
        self.art = self.p / "arte"
        self.art.mkdir()
        posteres(self.art, self.ig)
        base = self.p / "midia"
        for x in ("series2", "reservada", "filmesreserv", "volume", "musicareserv"):
            (base / x).mkdir(exist_ok=True)
        for nfo in base.rglob("*.nfo"):  # o laboratório escreve "Episodio" sem acento
            nfo.write_text(nfo.read_text().replace("<title>Episodio ", "<title>Episode " if self.ig else "<title>Episódio "))
        for pasta, bib, titulo, *_ in L.SERIES + L.FILMES:
            (base / bib / pasta / "poster.jpg").write_bytes((self.art / f"{titulo}.jpg").read_bytes())
        for pasta, bib, titulo, *_ in L.DISCOS:   # a capa do disco vem do Jellyfin, não do Lidarr
            (base / bib / pasta / "folder.jpg").write_bytes((self.art / f"{titulo}.jpg").read_bytes())

    def acervo_arr(self):
        agora, i = datetime.now(timezone.utc), self.ig
        s, r = self.sonarr, self.radarr
        ha = lambda dias: L.iso(agora - timedelta(days=dias, hours=1))
        nome = lambda n: f"{'Episode' if i else 'Episódio'} {n}"

        def serie(t, ano, tvdb):
            x = {"id": len(s.series) + 1, "title": t, "titleSlug": f"serie-{tvdb}", "year": ano, "tvdbId": tvdb, "tmdbId": 0, "imdbId": "", "monitored": True}
            s.series.append(x)
            s.posteres[x["id"]] = (self.art / f"{t}.jpg").read_bytes()
            return x

        def ep(x, n, arquivo, quando):
            e = {"id": len(s.eps) + 1, "seriesId": x["id"], "tvdbId": x["tvdbId"] * 1000 + 100 + n, "seasonNumber": 1, "episodeNumber": n,
                 "title": nome(n), "airDateUtc": quando, "hasFile": arquivo, "monitored": True}
            s.eps.append(e)
            return e
        for k, a in enumerate(ACERVO_S):
            x = serie(a[i], a[2], 100 + k)
            for n in range(1, a[4] + 1):
                e = ep(x, n, True, ha(a[7].get(n, 60) + 1))
                s.hist.append({"id": len(s.hist) + 1, "seriesId": x["id"], "episodeId": e["id"], "date": ha(a[7].get(n, 60)), "eventType": "downloadFolderImported", "episode": e})
            if k in (0, 2, 5):
                ep(x, a[4] + 1, False, L.iso(agora + timedelta(days=k + 1, hours=3)))
        falta = ep(s.series[4], 6, False, ha(1))
        orb = serie(SO_ARR_S[i], SO_ARR_S[2], 150)
        baixa = lambda id_, resto, tempo, **k: {"id": id_, "size": 100.0, "sizeleft": resto, "timeleft": tempo, "status": "downloading",
                                               "trackedDownloadState": "downloading", "trackedDownloadStatus": "ok", "downloadId": f"D{id_}", **k}
        for n, resto in ((1, 28.0), (2, 81.0)):
            e = ep(orb, n, False, ha(n))
            s.fila.append(baixa(n, resto, "00:1%d:00" % n, seriesId=orb["id"], episodeId=e["id"], seasonNumber=1, episode=e))

        def filme(t, ano, tmdb, dias=None, saiu=True):
            m = {"id": len(r.filmes) + 1, "title": t, "year": ano, "tmdbId": tmdb, "imdbId": "", "hasFile": dias is not None, "monitored": True, "isAvailable": saiu}
            if dias is not None:
                m["movieFile"] = {"dateAdded": ha(dias)}
            r.filmes.append(m)
            r.posteres[m["id"]] = (self.art / f"{t}.jpg").read_bytes()
            return m
        for k, f in enumerate(ACERVO_F):
            filme(f[i], f[2], 200 + k, f[4])
        v = filme(SO_ARR_F[i], SO_ARR_F[2], 250)
        r.fila = [baixa(1, 45.0, "00:22:00", movieId=v["id"])]
        filme(FALTA_F[i], FALTA_F[2], 251, saiu=False)

        lid = self.lidarr

        def disco(m, dia, tem, faixas, grupo):
            x = {"id": len(lid.discos) + 1, "title": m[i], "foreignAlbumId": L.mbid(grupo), "releaseDate": dia, "monitored": True, "artist": {"artistName": m[2 + i], "monitored": True},
                 "statistics": {"trackFileCount": tem, "trackCount": faixas}, "releases": [], "images": [{"coverType": "cover"}]}
            lid.discos.append(x)
            lid.posteres[x["id"]] = (self.art / f"{m[i]}.jpg").read_bytes()
            return x
        for k, m in enumerate(ACERVO_M):
            x = disco(m, f"{m[4]}-03-01T00:00:00Z", m[7], m[7], f"demo-{k}")
            lid.hist.append({"id": k + 1, "albumId": x["id"], "eventType": "trackFileImported", "date": ha(m[6])})
        lid.fila = [baixa(1, 36.0, "00:08:00", album=disco(SO_ARR_M, "2026-12-01T00:00:00Z", 0, 10, "demo-fila"))]
        lid.discos[-1]["monitored"] = False      # só na fila: não repetir em "sem arquivo"
        for k, m in enumerate(FUTURO_M):
            disco(m, (agora + timedelta(days=m[6])).strftime("%Y-%m-%dT00:00:00Z"), 0, 10, f"demo-futuro-{k}")
        disco(FALTA_M, "2023-05-01T00:00:00Z", 0, 10, "demo-falta")

    def assistir(self):
        """Marca no Jellyfin o que a pessoa já viu e o que ficou pela metade."""
        q = f"userId={self.admin_id}"
        for it in self.api("GET", f"/Items?{q}&recursive=true&includeItemTypes=Episode", token=self.admin)["Items"]:
            a = next(x for x in ACERVO_S if x[self.ig] == it["SeriesName"])
            if it["IndexNumber"] <= a[5]:
                self.api("POST", f"/UserPlayedItems/{it['Id']}?{q}", token=self.admin)
            elif a[6] and it["IndexNumber"] == a[6][0]:
                self.api("POST", f"/UserItems/{it['Id']}/UserData?{q}", {"PlaybackPositionTicks": int(it["RunTimeTicks"] * a[6][1] / 100), "Played": False}, self.admin)
        # Sem isto todos os discos teriam chegado "hoje": o Jellyfin usa a data do arquivo, criado agora.
        for it in self.api("GET", f"/Items?{q}&recursive=true&includeItemTypes=MusicAlbum", token=self.admin)["Items"]:
            m = next(x for x in ACERVO_M if x[self.ig] == it["Name"])
            d = self.api("GET", f"/Items/{it['Id']}?{q}", token=self.admin)
            d["DateCreated"] = L.iso(datetime.now(timezone.utc) - timedelta(days=m[6], hours=1))
            self.api("POST", f"/Items/{it['Id']}", d, self.admin)


if __name__ == "__main__":
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("--imagem", required=True)
    a.add_argument("--saida", required=True)
    a.add_argument("--lingua", choices=["pt", "en"], default="pt")
    a.add_argument("--manter", action="store_true")
    op = a.parse_args()
    os.makedirs(op.saida, exist_ok=True)
    lab = Demo(tempfile.mkdtemp(prefix="porassistir-demo-", dir=L.TEMP), op.imagem, int(op.lingua == "en"))
    try:
        lab.subir()
        lab.assistir()
        subprocess.run(["node", str(AQUI / "capturas.mjs"), "telas", op.saida],
                       env=os.environ | {"PAINEL_URL": lab.painel, "USUARIO": lab.ADMIN, "SENHA": L.SENHA, "LINGUA": op.lingua}, check=True)
        if op.manter:
            input(f"No ar em {lab.painel} (usuário {lab.ADMIN}, senha {L.SENHA}). Enter destrói. ")
    finally:
        lab.descer()
