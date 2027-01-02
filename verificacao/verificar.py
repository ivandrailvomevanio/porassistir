#!/usr/bin/env python3
"""Confere o "Por Assistir e Ouvir" contra o Jellyfin, o Sonarr, o Radarr e o Lidarr, item por item. Só biblioteca padrão.

    python3 verificar.py lab  --imagem por-assistir-e-ouvir:X.Y.Z     laboratório local, com os casos difíceis
    python3 verificar.py real                                instalação de verdade, SOMENTE LEITURA

Termina com APROVADO (código 0) ou REPROVADO (código 1). `--json arquivo` grava o resultado completo.

Independente de propósito: não importa nada do painel e calcula a verdade por OUTRAS rotas. Ex.: o painel
pergunta ao Sonarr "o que falta?"; aqui se leem todos os episódios e se deduz o que falta.

Modo real, por variáveis de ambiente (NOME_FILE lê de arquivo; segredo nunca vai em argumento):
  PAINEL_URL, JELLYFIN_URL                              endereços alcançáveis daqui
  SONARR_URL, RADARR_URL, LIDARR_URL                    só os que a instalação usa
  JELLYFIN_USER e JELLYFIN_PASSWORD                     conta a conferir; sem elas usa Quick Connect
                                                        (2 códigos: um para o painel, um para este programa)
  SONARR_API_KEY, RADARR_API_KEY, LIDARR_API_KEY        usadas só em GET
  ARRIVAL_DAYS, UPCOMING_DAYS                           iguais às do painel (padrão 14 e 14)
"""
import argparse, collections, http.cookiejar, json, os, re, subprocess, sys, tempfile, threading, time, urllib.error, urllib.parse, urllib.request
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone

UTC = timezone.utc
CORTE = 300        # máximo de cartões por lista que o painel envia
resultados = []
conta_atual = threading.local()   # cada conta é conferida numa linha paralela e guarda o seu resultado aqui


def quando(s):
    if not s:
        return datetime.min.replace(tzinfo=UTC)
    s = re.sub(r"\.\d+", "", s).replace("Z", "+00:00")
    d = datetime.fromisoformat(s)
    return d if d.tzinfo else d.replace(tzinfo=UTC)


def anota(grupo, nome, ok, detalhe=""):
    """ok: True, False ou None (observação, não reprova)."""
    getattr(conta_atual, "lista", resultados).append({"grupo": grupo, "nome": nome, "ok": ok, "detalhe": detalhe})
    if not hasattr(conta_atual, "lista"):
        mostra(grupo, nome, ok, detalhe)


def mostra(grupo, nome, ok, detalhe):
    print({True: "  ok     ", False: "  FALHA  ", None: "  obs.   "}[ok] + f"[{grupo}] {nome}" + (f" — {detalhe}" if detalhe and ok is not True else ""), flush=True)


def compara(grupo, nome, esperado, visto, toleradas=()):
    """esperado e visto: {chave: rótulo}. Compara nos dois sentidos."""
    falta = [esperado[k] for k in esperado if k not in visto]
    sobra = [visto[k] for k in visto if k not in esperado and k not in toleradas]
    d = "; ".join(x for x in (falta and f"faltam {len(falta)} no painel, ex.: {falta[:3]}", sobra and f"sobram {len(sobra)} no painel, ex.: {sobra[:3]}") if x)
    anota(grupo, f"{nome} ({len(esperado)})", not d, d)


class Sem(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a):
        return None


class Cliente:
    def __init__(self, base, cab=None):
        self.base, self.cab, self.corpos = base.rstrip("/"), cab or {}, []
        self.pote = http.cookiejar.CookieJar()
        self.abre = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.pote), Sem)

    def pede(self, metodo, rota, corpo=None, cab=None, seg=60):
        d = None if corpo is None else json.dumps(corpo).encode()
        r = urllib.request.Request(self.base + rota, d, {**self.cab, **({"Content-Type": "application/json"} if d else {}), **(cab or {})}, method=metodo)
        try:
            with self.abre.open(r, timeout=seg) as x:
                cod, b, h = x.status, x.read(), x.headers
        except urllib.error.HTTPError as e:
            cod, b, h = e.code, e.read(), e.headers
        self.corpos.append((rota, str(h).encode() + b))
        try:
            return cod, json.loads(b)
        except ValueError:
            return cod, b

    def get(self, rota, **q):
        c, v = self.pede("GET", rota + ("?" + urllib.parse.urlencode(q) if q else ""))
        if c != 200:
            raise RuntimeError(f"GET {rota}: HTTP {c}")
        return v


class Jellyfin(Cliente):
    def __init__(self, base, disp="verificador"):
        super().__init__(base)
        self.disp = disp
        self.identifica()

    def identifica(self, token=""):
        self.cab = {"Authorization": f'MediaBrowser Client="verificador", Device="verificador", DeviceId="{self.disp}", Version="1"' + (f', Token="{token}"' if token else "")}

    def entra(self, usuario, senha):
        c, r = self.pede("POST", "/Users/AuthenticateByName", {"Username": usuario, "Pw": senha})
        if c != 200:
            raise SystemExit(f"Jellyfin recusou o login do verificador: HTTP {c}")
        return self.pronto(r)

    def pronto(self, r):
        self.identifica(r["AccessToken"])
        self.uid, self.nome, self.admin = r["User"]["Id"], r["User"]["Name"], r["User"]["Policy"]["IsAdministrator"]
        return self

    def tudo(self, tipos, pai):
        itens, ini = [], 0
        while True:
            p = self.get("/Items", userId=self.uid, parentId=pai, recursive="true", includeItemTypes=tipos, fields="ProviderIds,DateCreated",
                         enableUserData="true", collapseBoxSetItems="false", startIndex=ini, limit=250, sortBy="SortName")
            itens += p["Items"]
            ini += 250
            if ini >= p["TotalRecordCount"]:
                return itens

    def acervo(self):
        """Percorre biblioteca por biblioteca o que ESTA pessoa pode ver."""
        a = {"Series": {}, "Episode": {}, "Movie": {}}
        for v in self.get("/UserViews", userId=self.uid)["Items"]:
            if v.get("CollectionType") in ("tvshows", "movies", None, "mixed"):
                for it in self.tudo("Series,Episode,Movie", v["Id"]):
                    if it.get("LocationType") != "Virtual":
                        a[it["Type"]][it["Id"]] = it
        return a

    def discos(self):
        """Discos que ESTA pessoa pode ver, biblioteca por biblioteca."""
        return [it for v in self.get("/UserViews", userId=self.uid)["Items"] if v.get("CollectionType") == "music" for it in self.tudo("MusicAlbum", v["Id"])]


def confere_musica(g, jf, d, dias):
    """Verdade: percorre as bibliotecas de música faixa por faixa e soma por disco (o painel pergunta só pelas já tocadas)."""
    bibs = [v["Id"] for v in jf.get("/UserViews", userId=jf.uid)["Items"] if v.get("CollectionType") == "music"]
    anota(g, "a seção existe só para quem tem biblioteca de música", d["library"] == bool(bibs), f"painel {d['library']}, bibliotecas {len(bibs)}")
    if not bibs:
        anota(g, "sem biblioteca: nada é dito, nem zero", not any(d.get(x) for x in ("added", "unheard")) and d["unheardAlbums"] is None)
        return
    discos = {a["Id"]: a for a in jf.discos()}
    faixas = [f for b in bibs for f in jf.tudo("Audio", b)]
    por, soltas = collections.defaultdict(list), {}
    for f in faixas:
        if f.get("AlbumId"):
            por[f["AlbumId"]].append(f["UserData"]["Played"])
        else:
            soltas[f["Id"]] = f
    tudo = {**discos, **soltas}
    nome = lambda k: f"{tudo[k]['Name']} [{k[:6]}]"
    ouvir = {k for k in discos if not any(por[k])} | {k for k, f in soltas.items() if not f["UserData"]["Played"]}
    vis = {id_jf(c): c for c in d["added"]["items"]}
    anota(g, "nada repetido", len(vis) == len(d["added"]["items"]) and len({id_jf(c) for c in d["unheard"]["items"]}) == len(d["unheard"]["items"]))
    if len(tudo) <= CORTE:
        compara(g, "últimas adicionadas: discos e faixas soltas", {k: nome(k) for k in tudo}, {k: rot(c) for k, c in vis.items()})
        compara(g, "por ouvir", {k: nome(k) for k in ouvir}, {id_jf(c): rot(c) for c in d["unheard"]["items"]})
    total(g, "últimas adicionadas", d["added"], len(tudo))
    total(g, "por ouvir", d["unheard"], len(ouvir))
    n = (sum(k in discos for k in ouvir), sum(k in soltas for k in ouvir))
    anota(g, "discos e faixas do resumo", (d["unheardAlbums"], d["unheardTracks"]) == n, f"painel {d['unheardAlbums']} e {d['unheardTracks']}, Jellyfin {n}")
    datas = [quando(c["date"]) for c in d["added"]["items"]]
    ruim = [rot(c) for k, c in vis.items() if k in tudo and abs((quando(c["date"]) - quando(tudo[k]["DateCreated"])).total_seconds()) > 1]
    anota(g, "data de cada uma, da mais nova para a mais antiga", not ruim and datas == sorted(datas, reverse=True), f"ex.: {ruim[:3]}")
    ruim = [rot(c) for k, c in vis.items() if k in tudo and (c.get("name", "") != (tudo[k].get("AlbumArtist") or "") or c["title"] != tudo[k]["Name"] or (c["kind"] == "album") != (k in discos)
            or bool(c.get("poster")) != bool((tudo[k].get("ImageTags") or {}).get("Primary")) or (c.get("seen") == "no") != (k in ouvir))]
    anota(g, "nome, artista, capa e situação de cada uma", not ruim, f"ex.: {ruim[:3]}")


def rotulo(it):
    if it["Type"] == "Episode":
        return f"{it.get('SeriesName')} T{it.get('ParentIndexNumber')}E{it.get('IndexNumber')}"
    return f"{it['Name']} ({it.get('ProductionYear', '?')})"


def id_jf(c):
    m = re.search(r"[?&]id=([0-9a-fA-F]{32})", c.get("link", ""))
    return m and m[1].lower()


def rot(c):
    return f"{c['title']}" + (f" T{c['season']}E{c.get('episode', 0)}" if c["kind"] == "episode" else f" ({c.get('year', '?')})")


def total(grupo, nome, bloco, verdade):
    anota(grupo, f"{nome}: total mostrado", bloco["total"] == verdade, f"painel diz {bloco['total']}, a origem tem {verdade}")


def confere_jellyfin(g, jf, d, dias):
    a = jf.acervo()
    eps = {k: v for k, v in a["Episode"].items() if not v["UserData"]["Played"]}
    fil = {k: v for k, v in a["Movie"].items() if not v["UserData"]["Played"]}
    anota(g, "número de episódios por assistir", d["unseenEpisodes"] == len(eps), f"painel {d['unseenEpisodes']}, Jellyfin {len(eps)}")
    anota(g, "número de filmes por assistir", d["unseenMovies"] == len(fil), f"painel {d['unseenMovies']}, Jellyfin {len(fil)}")

    por_serie = collections.Counter(e["SeriesId"] for e in eps.values())
    vis = {id_jf(c): c for c in d["series"]["items"]}
    compara(g, "séries com episódio por ver", {k: rotulo(a["Series"][k]) if k in a["Series"] else k for k in por_serie}, {k: rot(c) for k, c in vis.items()})
    ruim = [f"{rot(c)}: painel {c.get('unseen')}, Jellyfin {por_serie[k]}" for k, c in vis.items() if k in por_serie and c.get("unseen") != por_serie[k]]
    anota(g, "quantos faltam em cada série", not ruim, "; ".join(ruim[:3]))
    total(g, "séries", d["series"], len(por_serie))
    corte = datetime.now(UTC) - timedelta(days=dias)
    novos = {k for k, e in eps.items() if quando(e.get("DateCreated")) > corte}
    marc = {id_jf(n) for c in d["series"]["items"] for n in c.get("new", [])}
    compara(g, "episódios marcados como novos", {k: rotulo(eps[k]) for k in novos}, {k: k for k in marc})

    vis = {id_jf(c): rot(c) for c in d["movies"]["items"]}
    ordem = sorted(fil, key=lambda k: quando(fil[k].get("DateCreated")), reverse=True)
    if len(fil) > CORTE:
        anota(g, f"filmes cortados em {CORTE}, todos legítimos", len(vis) == CORTE and set(vis) <= set(fil), f"{len(vis)} cartões")
    else:
        compara(g, "filmes por ver", {k: rotulo(fil[k]) for k in ordem}, vis)
    total(g, "filmes", d["movies"], len(fil))

    meio = {k: v for t in ("Episode", "Movie") for k, v in a[t].items() if v["UserData"].get("PlaybackPositionTicks", 0) > 0}
    vis = {id_jf(c): c for c in d["resume"]["items"]}
    if len(meio) <= 30:
        compara(g, "continuar assistindo", {k: rotulo(v) for k, v in meio.items()}, {k: rot(c) for k, c in vis.items()})
    total(g, "continuar assistindo", d["resume"], len(meio))
    ruim = []
    for k, c in vis.items():
        if k in meio and meio[k].get("RunTimeTicks"):
            p = meio[k]["UserData"]["PlaybackPositionTicks"] * 100 / meio[k]["RunTimeTicks"]
            if abs(p - c.get("progress", 0)) > 1:
                ruim.append(f"{rot(c)}: painel {c.get('progress', 0):.0f}%, Jellyfin {p:.0f}%")
    anota(g, "percentual de continuar assistindo", not ruim, "; ".join(ruim[:3]))

    # "A seguir" é regra do próprio Jellyfin: a verdade é a resposta dele, sem limite.
    prox = {i["Id"]: i for i in jf.get("/Shows/NextUp", userId=jf.uid, enableResumable="false", limit=1000)["Items"]}
    vis = {id_jf(c): rot(c) for c in d["nextUp"]["items"]}
    esperado = dict(list(prox.items())[:30])
    compara(g, "a seguir", {k: rotulo(v) for k, v in esperado.items()}, vis)
    total(g, "a seguir", d["nextUp"], len(prox))

    sess = [s for s in jf.get("/Sessions", activeWithinSeconds=300) if (s.get("NowPlayingItem") or {}).get("Type") in ("Episode", "Movie") and (jf.admin or s.get("UserId") == jf.uid)]
    compara(g, "assistindo agora", {s["NowPlayingItem"]["Id"]: rotulo(s["NowPlayingItem"]) for s in sess}, {id_jf(c): rot(c) for c in d["playing"]["items"]})
    return a


def ids_de(it):
    return {(k.lower(), str(v).lower()) for k, v in (it.get("ProviderIds") or {}).items() if v}


def ids_arr(x):
    return {(n, str(x[c]).lower()) for n, c in (("tvdb", "tvdbId"), ("tmdb", "tmdbId"), ("imdb", "imdbId")) if x.get(c)}


def situacao(copias):
    """Cópias do título no Jellyfin → ausente, visto, por ver ou misto (cada cópia diz uma coisa)."""
    if not copias:
        return "absent"
    v = {c["UserData"]["Played"] for c in copias}
    return "misto" if len(v) == 2 else ("visto" if v == {True} else "no")


def confere_chegou(g, itens, sit, tolera, bloco, chave, copias):
    """itens: {chave: rótulo} que chegaram; sit: {chave: situação}."""
    limitado = bloco["limited"]
    b = bloco["arrived"]
    deve = {k: r for k, r in itens.items() if sit[k] == "no" or (sit[k] == "absent" and not limitado)}
    mistos = {k for k in itens if sit[k] == "misto"}
    if mistos:
        anota(g, "chegaram: cópias com visto diferente", None, f"{len(mistos)} títulos, ex.: {[itens[k] for k in list(mistos)[:2]]}")
    vis = {chave(c): c for c in b["items"]}
    if len(vis) != len(b["items"]):
        anota(g, "chegaram: sem repetição", False, "o mesmo item aparece duas vezes")
    if b["total"] <= CORTE:
        compara(g, "chegaram e não foram vistos", deve, {k: rot(c) for k, c in vis.items()}, mistos | tolera)
    ruim = [f"{rot(c)}: painel '{c.get('seen')}', verdade '{sit[k]}'" for k, c in vis.items() if k in sit and sit[k] != "misto" and c.get("seen") != sit[k]]
    anota(g, "chegaram: já está no Jellyfin?", not ruim, "; ".join(ruim[:3]))
    ruim = [rot(c) for k, c in vis.items() if c.get("seen") == "no" and id_jf(c) not in {x["Id"] for x in copias.get(k, [])}]
    anota(g, "chegaram: o clique abre o título certo", not ruim, f"ex.: {ruim[:3]}")


def explica(g, jf, arr, fora, copias, ausentes):
    if jf != arr:
        anota(g, "por que o total do Jellyfin é outro", None, f"Jellyfin tem {jf} itens e a origem {arr} com arquivo: {len(fora)} só no Jellyfin (ex.: {sorted(fora)[:8]}), "
              f"{copias} cópias a mais, {ausentes} da origem fora do Jellyfin desta pessoa")


def num_arr(c, fonte):
    m = re.match(rf"/img/{fonte}/(\d+)", c.get("poster", ""))
    return int(m[1]) if m else c.get("link")


def paginas(cli, rota, **q):
    itens, p = [], 1
    while True:
        r = cli.get(rota, page=p, pageSize=250, **q)
        itens += r["records"]
        if p * 250 >= r["totalRecords"]:
            return itens
        p += 1


def confere_sonarr(g, son, acervo, d, dias, prox):
    agora = datetime.now(UTC)
    series = {s["id"]: s for s in son.get("/api/v3/series")}
    with ThreadPoolExecutor(4) as ex:
        eps = {e["id"]: e for l in ex.map(lambda i: son.get("/api/v3/episode", seriesId=i), series) for e in l}
        arqs = [a for l in ex.map(lambda i: son.get("/api/v3/episodefile", seriesId=i), series) for a in l]
    nome = lambda e: f"{series[e['seriesId']]['title']} T{e['seasonNumber']}E{e['episodeNumber']}"
    k_ep = lambda e: (e["seriesId"], e["seasonNumber"], e["episodeNumber"])
    k_c = lambda c: (num_arr(c, "sonarr"), c["season"], c.get("episode", 0))

    # Chegaram: primeira importação dentro da janela, com arquivo ainda presente.
    prim = {}
    for h in paginas(son, "/api/v3/history", sortKey="date", sortDirection="descending"):
        if h["eventType"] == "downloadFolderImported" and h["episodeId"] in eps and eps[h["episodeId"]]["hasFile"]:
            t = quando(h["date"])
            if t >= agora - timedelta(days=dias + 1):
                prim[h["episodeId"]] = min(t, prim.get(h["episodeId"], t))
    borda = agora - timedelta(days=dias)
    por_id, por_serie = collections.defaultdict(list), collections.defaultdict(list)
    for s in acervo["Series"].values():
        for i in ids_de(s):
            por_id[i].append(s["Id"])
    for e in acervo["Episode"].values():
        por_serie[e["SeriesId"]].append(e)
    itens, sit, copias, tolera = {}, {}, {}, set()
    for i, t in prim.items():
        e = eps[i]
        k = k_ep(e)
        casas = {x for y in ids_arr(series[e["seriesId"]]) for x in por_id.get(y, [])}
        cand = [x for c in casas for x in por_serie[c]]
        achou = [x for x in cand if e.get("tvdbId") and ("tvdb", str(e["tvdbId"])) in ids_de(x)] or \
                [x for x in cand if x.get("ParentIndexNumber") == e["seasonNumber"] and x.get("IndexNumber") is not None
                 and x["IndexNumber"] <= e["episodeNumber"] <= (x.get("IndexNumberEnd") or x["IndexNumber"])]
        if t < borda:      # dia da borda da janela: aparecer ou não é aceitável
            tolera.add(k)
            sit[k], copias[k] = situacao(achou), achou
            continue
        itens[k], sit[k], copias[k] = nome(e), situacao(achou), achou
    confere_chegou(g, itens, sit, tolera, d, k_c, copias)
    # Por que o total do Jellyfin difere do Sonarr: arquivo que o Sonarr não conhece ou cópia a mais.
    donos = collections.defaultdict(set)
    for s in series.values():
        for i in ids_arr(s):
            donos[i].add(s["id"])
    tem = {k_ep(e) for e in eps.values() if e["hasFile"]}
    achados = collections.Counter()
    fora = []
    for e in acervo["Episode"].values():
        dono = {x for i in ids_de(acervo["Series"].get(e["SeriesId"], {})) for x in donos.get(i, ())}
        ini = e.get("IndexNumber") or 0
        ks = {(x, e.get("ParentIndexNumber"), n) for x in dono for n in range(ini, (e.get("IndexNumberEnd") or ini) + 1)} & tem
        achados.update(ks)
        if not ks:
            fora.append(rotulo(e))
    explica(g, len(acervo["Episode"]), len(tem), fora, sum(n - 1 for n in achados.values()), len(tem - set(achados)))
    com_hist = {eps[i].get("episodeFileId") for i in prim}
    soltos = [a for a in arqs if quando(a["dateAdded"]) > borda and "episodeFileId" in next(iter(eps.values()), {}) and a["id"] not in com_hist]
    if soltos:
        anota(g, "arquivos novos sem registro de importação", None, f"{len(soltos)} arquivos adicionados à mão na janela não aparecem em 'chegaram'")

    if d["limited"]:
        anota(g, "usuário comum não recebe fila, faltantes nem próximos", not any(d.get(x) for x in ("downloading", "missing", "upcoming")))
        return
    falta = {k_ep(e): nome(e) for e in eps.values() if not e["hasFile"] and e["monitored"] and series[e["seriesId"]]["monitored"] and e.get("airDateUtc") and quando(e["airDateUtc"]) < agora}
    recem = {k_ep(e) for e in eps.values() if e.get("airDateUtc") and agora - timedelta(hours=3) < quando(e["airDateUtc"]) < agora + timedelta(minutes=5)}
    vis = {k_c(c): rot(c) for c in d["missing"]["items"]}
    if len(falta) > CORTE:
        anota(g, f"já exibidos sem arquivo: cortados em {CORTE}, todos legítimos", set(vis) <= set(falta), "")
    else:
        compara(g, "já exibidos, sem arquivo", {k: v for k, v in falta.items() if k not in recem or k in vis}, vis, recem)
    total(g, "já exibidos, sem arquivo", d["missing"], len(falta) if abs(len(falta) - d["missing"]["total"]) > len(recem) else d["missing"]["total"])

    def fut(n):
        return {k_ep(e): nome(e) for e in eps.values() if not e["hasFile"] and e["monitored"] and series[e["seriesId"]]["monitored"] and e.get("airDateUtc") and agora < quando(e["airDateUtc"]) <= agora + timedelta(days=n)}
    compara(g, "próximos a exibir", fut(prox), {k_c(c): rot(c) for c in d["upcoming"]["items"]}, set(fut(prox + 1)) | recem)
    fila = [q for q in paginas(son, "/api/v3/queue", includeEpisode="true", includeUnknownSeriesItems="false") if q.get("seriesId") in series]
    baix = {q.get("downloadId") or q["id"] for q in fila}
    total(g, "baixando (downloads)", d["downloading"], len(baix))
    anota(g, "baixando: episódios somados", sum(c.get("count", 1) for c in d["downloading"]["items"]) == len(fila), f"painel {sum(c.get('count', 1) for c in d['downloading']['items'])}, Sonarr {len(fila)}")


def confere_radarr(g, rad, acervo, d, dias):
    agora = datetime.now(UTC)
    filmes = {m["id"]: m for m in rad.get("/api/v3/movie")}
    nome = lambda m: f"{m['title']} ({m['year']})"
    por_id = collections.defaultdict(list)
    for f in acervo["Movie"].values():
        for i in ids_de(f):
            por_id[i].append(f)
    itens, sit, copias, tolera = {}, {}, {}, set()
    for i, m in filmes.items():
        if m["hasFile"] and m.get("movieFile"):
            t = quando(m["movieFile"]["dateAdded"])
            if t > agora - timedelta(days=dias, minutes=5):
                achou = list({x["Id"]: x for y in ids_arr(m) for x in por_id.get(y, [])}.values())
                sit[i], copias[i] = situacao(achou), achou
                if t < agora - timedelta(days=dias):
                    tolera.add(i)
                else:
                    itens[i] = nome(m)
    k_c = lambda c: num_arr(c, "radarr")
    com_arq = {i: ids_arr(m) for i, m in filmes.items() if m["hasFile"]}
    achados, fora = collections.Counter(), []
    for f in acervo["Movie"].values():
        ks = [i for i, x in com_arq.items() if x & ids_de(f)]
        achados.update(ks)
        if not ks:
            fora.append(rotulo(f))
    explica(g, len(acervo["Movie"]), len(com_arq), fora, sum(n - 1 for n in achados.values()), len(set(com_arq) - set(achados)))
    confere_chegou(g, itens, sit, tolera, d, k_c, copias)
    if d["limited"]:
        anota(g, "usuário comum não recebe fila nem faltantes", not any(d.get(x) for x in ("downloading", "missing")))
        return
    fila = {q["movieId"] for q in paginas(rad, "/api/v3/queue", includeUnknownMovieItems="false") if q.get("movieId") in filmes}
    compara(g, "baixando", {i: nome(filmes[i]) for i in fila}, {k_c(c): rot(c) for c in d["downloading"]["items"]})
    falta = {i: nome(m) for i, m in filmes.items() if not m["hasFile"] and m["monitored"] and i not in fila}
    compara(g, "monitorados, sem arquivo", falta, {k_c(c): rot(c) for c in d["missing"]["items"]})
    total(g, "monitorados, sem arquivo", d["missing"], len(falta))
    ruim = [rot(c) for c in d["missing"]["items"] if bool(c.get("released")) != bool(filmes[k_c(c)]["isAvailable"])]
    anota(g, "monitorados: já disponível?", not ruim, f"ex.: {ruim[:3]}")


def confere_lidarr(g, lid, jf, d, dias, prox):
    """Verdade: a coleção inteira, os arquivos de cada disco e o histórico completo (o painel usa rotas já filtradas)."""
    agora = datetime.now(UTC)
    discos = {x["id"]: x for x in lid.get("/api/v1/album")}
    nome = lambda x: f"{x['artist']['artistName']} - {x['title']} [{x['id']}]"
    prim = {}
    for h in paginas(lid, "/api/v1/history", sortKey="date", sortDirection="descending"):
        if h["eventType"] == "trackFileImported" and h["albumId"] in discos:
            t = quando(h["date"])
            if t >= agora - timedelta(days=dias + 1):
                prim[h["albumId"]] = min(t, prim.get(h["albumId"], t))
    arquivos = {i: len(lid.get("/api/v1/trackfile", albumId=i)) for i in prim}
    por_id = collections.defaultdict(list)
    for a in jf.discos():
        p = {k.lower(): str(v).lower() for k, v in (a.get("ProviderIds") or {}).items() if v}
        if p.get("musicbrainzreleasegroup"):
            por_id["g", p["musicbrainzreleasegroup"]].append(a["Id"])
        elif p.get("musicbrainzalbum"):
            por_id["e", p["musicbrainzalbum"]].append(a["Id"])
    casa = lambda x: por_id.get(("g", x["foreignAlbumId"].lower())) or [y for e in x["releases"] for y in por_id.get(("e", e["foreignReleaseId"].lower()), [])]
    chegou = {i: t for i, t in prim.items() if arquivos[i]}
    borda = agora - timedelta(days=dias)
    deve = {i: nome(discos[i]) for i, t in chegou.items() if t >= borda and (casa(discos[i]) or not d["limited"])}
    # Disco sem capa não traz número no endereço da imagem: acha pelo link.
    grupo = {x["foreignAlbumId"]: i for i, x in discos.items()}
    por_jf = {y: i for i, x in discos.items() for y in casa(x)}
    k_c = lambda c: num_arr(c, "lidarr") if c.get("poster") else por_jf.get(id_jf(c)) or grupo.get(c["link"].rsplit("/", 1)[-1])
    vis = {k_c(c): c for c in d["arrived"]["items"]}
    anota(g, "chegaram: sem repetição", len(vis) == len(d["arrived"]["items"]))
    compara(g, "discos que chegaram", deve, {k: rot(c) for k, c in vis.items()}, {i for i, t in chegou.items() if t < borda})
    total(g, "discos que chegaram", d["arrived"], len(vis))
    ruim = [rot(c) for k, c in vis.items() if k in discos and (c["name"], c.get("have", 0), c["tracks"]) != (discos[k]["artist"]["artistName"], arquivos.get(k), discos[k]["statistics"]["trackCount"])]
    anota(g, "chegaram: artista e faixas certos", not ruim, f"ex.: {ruim[:3]}")
    ruim = [rot(c) for k, c in vis.items() if k in chegou and abs((quando(c["date"]) - chegou[k]).total_seconds()) > 1]
    anota(g, "chegaram: data da primeira faixa", not ruim, f"ex.: {ruim[:3]}")
    ruim = [rot(c) for k, c in vis.items() if k in discos and ((id_jf(c) not in casa(discos[k])) if casa(discos[k]) else (c.get("seen") != "absent" or not c["link"].endswith("/album/" + discos[k]["foreignAlbumId"])))]
    anota(g, "chegaram: o clique abre o disco certo, no Jellyfin ou no Lidarr", not ruim, f"ex.: {ruim[:3]}")
    if d["limited"]:
        anota(g, "usuário comum não recebe fila, faltantes nem lançamentos", not any(d.get(x) for x in ("downloading", "missing", "upcoming")))
        return
    mon = {i: x for i, x in discos.items() if x["monitored"] and x["artist"]["monitored"] and x.get("releaseDate")}
    falta = {i: nome(x) for i, x in mon.items() if quando(x["releaseDate"]) <= agora and x["statistics"]["trackFileCount"] < x["statistics"]["trackCount"]}
    vis = {k_c(c): rot(c) for c in d["missing"]["items"]}
    if len(falta) > CORTE:
        anota(g, f"lançados sem arquivo: cortados em {CORTE}, todos legítimos", len(vis) == CORTE and set(vis) <= set(falta), "")
    else:
        compara(g, "lançados, sem arquivo", falta, vis)
    total(g, "lançados, sem arquivo", d["missing"], len(falta))
    fut = {i: nome(x) for i, x in mon.items() if agora < quando(x["releaseDate"]) <= agora + timedelta(days=prox) and not x["statistics"]["trackFileCount"]}
    compara(g, "próximos lançamentos", fut, {k_c(c): rot(c) for c in d["upcoming"]["items"]})
    ruim = [rot(c) for c in d["upcoming"]["items"] + d["missing"]["items"] if c.get("date") and c["date"][:10] != discos[k_c(c)]["releaseDate"][:10]]
    anota(g, "dia do lançamento certo", not ruim, f"ex.: {ruim[:3]}")
    fila = {q["albumId"] for q in paginas(lid, "/api/v1/queue", includeAlbum="true", includeUnknownArtistItems="false") if q.get("albumId") in discos}
    compara(g, "baixando", {i: nome(discos[i]) for i in fila}, {k_c(c): rot(c) for c in d["downloading"]["items"]})
    total(g, "baixando", d["downloading"], len(fila))


def painel_entra(url, usuario, senha):
    p = Cliente(url)
    c, r = p.pede("POST", "/api/login", {"username": usuario, "password": senha})
    if c != 200:
        raise SystemExit(f"o painel recusou o login: HTTP {c} {r}")
    return p


def confere_conta(g, painel, jf, son, rad, lid, dias, prox):
    """Tudo de uma conta. Lista que muda durante a leitura é conferida de novo antes de reprovar."""
    for vez in (1, 2):
        conta_atual.lista = lista = []
        dj = painel.get("/api/jellyfin")
        ac = confere_jellyfin(f"{g}/Jellyfin", jf, dj, dias)
        confere_musica(f"{g}/Música", jf, painel.get("/api/music"), dias)
        if son:
            confere_sonarr(f"{g}/Sonarr", son, ac, painel.get("/api/sonarr"), dias, prox)
        if rad:
            confere_radarr(f"{g}/Radarr", rad, ac, painel.get("/api/radarr"), dias)
        if lid:
            confere_lidarr(f"{g}/Lidarr", lid, jf, painel.get("/api/lidarr"), dias, prox)
        del conta_atual.lista
        if vez == 2 or all(r["ok"] is not False for r in lista):
            return lista
        time.sleep(int(os.environ.get("CACHE_SECONDS", 30)) + 2)


def junta(listas):
    for lista in listas:
        for r in lista:
            resultados.append(r)
            mostra(**r)


def confere_tela(painel, jf, usuario, senha, saida):
    """Abre o painel num navegador de verdade (tela.mjs) e soma o resultado dele ao desta conferência."""
    os.makedirs(saida, exist_ok=True)
    r = subprocess.run(["node", os.path.join(os.path.dirname(os.path.abspath(__file__)), "tela.mjs")], capture_output=True, text=True, timeout=240,
                       env={**os.environ, "PAINEL_URL": painel, "JELLYFIN_URL": jf, "USUARIO": usuario, "SENHA": senha, "SAIDA": os.path.abspath(saida)})
    conta_atual.lista = lista = []
    linhas = [json.loads(x) for x in r.stdout.splitlines() if x.startswith("{")]
    for x in linhas:
        anota("Tela", x["nome"], x["ok"], x.get("detalhe", ""))
    anota("Tela", "o teste de tela chegou ao fim", r.returncode == 0 and bool(linhas), r.stderr[-400:])
    del conta_atual.lista
    return lista


def confere_porta(url, painel, segredos):
    """Segurança que vale em qualquer instalação e não altera nada."""
    g = "Segurança"
    anon = Cliente(url)
    for r in ("/api/me", "/api/jellyfin", "/api/music", "/api/sonarr", "/api/radarr", "/api/lidarr", "/img/sonarr/1", "/img/radarr/1", "/img/lidarr/1", "/img/jellyfin/" + "0" * 32):
        c, _ = anon.pede("GET", r)
        anota(g, f"sem login, {r[:16]} é recusado", c == 401, f"HTTP {c}")
    falso = Cliente(url)
    c, _ = falso.pede("GET", "/api/jellyfin", cab={"Cookie": "sessao=" + "A" * 200})
    anota(g, "sessão forjada é recusada", c == 401, f"HTTP {c}")
    c, _ = painel.pede("POST", "/api/logout", {}, {"Sec-Fetch-Site": "cross-site"})
    anota(g, "comando vindo de outro site é recusado", c == 403, f"HTTP {c}")
    for r in ("/img/sonarr/..%2f..%2fapi", "/img/jellyfin/http:%2f%2fexemplo", "/img/outro/1"):
        c, _ = painel.pede("GET", r)
        anota(g, f"imagem com endereço inventado é recusada ({r[5:18]})", c in (301, 307, 400, 404), f"HTTP {c}")
    for r in ("/", "/app.js", "/i18n.js", "/app.css", "/api/config"):
        painel.pede("GET", r)
    vaz = sorted({r for cli in (painel, anon) for r, b in cli.corpos for s in segredos if s and s.encode() in b})
    anota(g, "nenhuma chave aparece nas respostas ao navegador", not vaz, str(vaz))
    ck = [c for c in painel.pote if c.name == "sessao"]
    anota(g, "cookie de sessão inacessível a scripts", bool(ck) and ck[0].has_nonstandard_attr("HttpOnly"))


def prova_ouvi(jf, p, espera, g):
    """O botão "Já ouvi" e o Desfazer, conferidos no Jellyfin faixa por faixa."""
    disco = next(a for a in jf.discos() if a["Name"] == "So No Jellyfin")
    solta = next(c for c in p.get("/api/music")["unheard"]["items"] if c["kind"] == "track")
    faixas = lambda: {f["Id"]: (f["UserData"]["Played"], f["UserData"].get("PlayCount", 0) > 0) for f in jf.get("/Items", userId=jf.uid, albumIds=disco["Id"], includeItemTypes="Audio", recursive="true")["Items"]}
    fila = lambda: {id_jf(c) for c in p.get("/api/music")["unheard"]["items"]}
    antes, n = faixas(), p.get("/api/music")["unheardAlbums"]
    c, r = p.pede("POST", "/api/seen", {"ids": [disco["Id"], solta["id"]]})
    anota(g, "marca todas as faixas do disco e a faixa solta", c == 200 and len(r["items"]) == len(antes) + 1 and not r["failed"] and all(x[0] for x in faixas().values()), f"HTTP {c} {str(r)[:150]}")
    anota(g, "saem da lista na hora e o número do resumo desce", not fila() & {disco["Id"], solta["id"]} and p.get("/api/music")["unheardAlbums"] == n - 1)
    anota(g, "continuam em 'últimas adicionadas', sem o botão", {id_jf(x): x.get("seen") for x in p.get("/api/music")["added"]["items"]}.get(disco["Id"], "sumiu") is None)
    c, u = p.pede("POST", "/api/unseen", {"items": r["items"]})
    anota(g, "Desfazer devolve cada faixa ao estado de antes", c == 200 and not u["failed"] and faixas() == antes and {disco["Id"], solta["id"]} <= fila(), f"HTTP {c} {faixas()} {antes}")
    uma = next(iter(antes))
    jf.pede("POST", f"/UserPlayedItems/{uma}?userId={jf.uid}")
    anota(g, "ouvir uma faixa já tira o disco de 'por ouvir'", espera(lambda: disco["Id"] not in fila(), 15) is not None)
    c, r = p.pede("POST", "/api/seen", {"ids": [disco["Id"]]})
    p.pede("POST", "/api/unseen", {"items": r["items"]})
    anota(g, "Desfazer não apaga o que já estava ouvido", c == 200 and len(r["items"]) == len(antes) - 1 and faixas()[uma][0] and sum(x[0] for x in faixas().values()) == 1)
    jf.pede("DELETE", f"/UserPlayedItems/{uma}?userId={jf.uid}")


def espera(f, seg, passo=0.5):
    ini = time.time()
    while time.time() - ini < seg:
        if f():
            return time.time() - ini
        time.sleep(passo)
    return None


def sem_empate(d):
    """Itens com a mesma data não têm ordem definida (a versão anterior já varia entre duas leituras):
    compara o conteúdo inteiro e a sequência de datas, não a posição dentro do empate."""
    return {k: (sorted(json.dumps(i, sort_keys=True) for i in v["items"]), [i.get("date") for i in v["items"]], v["total"]) if isinstance(v, dict) else v for k, v in d.items()}


def confere_sem_lidarr(lab, antes, contas):
    """Quem não usa o Lidarr não pode perceber diferença, nem em relação à versão anterior (--comparar IMAGEM)."""
    import laboratorio as L
    g, sem = "Sem Lidarr", lab.subir_painel(nome="-sem", musica=False)
    p = painel_entra(sem, "chefe", L.SENHA)
    c, d = p.pede("GET", "/api/lidarr")
    anota(g, "a seção não existe", c == 404 and d == {"error": "disabled"} and p.get("/api/config")["lidarr"] is False and not p.get("/api/config")["problems"], f"HTTP {c} {d}")
    m, a = p.get("/api/music"), contas["chefe"][0].get("/api/music")
    anota(g, "a música do Jellyfin aparece igual, sem o Lidarr", m == a and m["added"]["total"] == len(L.DISCOS) + len(L.SOLTAS), str(m)[:200])
    if not antes:
        return
    velho = lab.subir_painel(antes, "-antes", False)
    for n in contas:
        a, b = painel_entra(velho, n, L.SENHA), painel_entra(sem, n, L.SENHA)
        for r in ("jellyfin", "sonarr", "radarr"):
            x, y = a.get("/api/" + r), b.get("/api/" + r)
            anota(g, f"{n}: /api/{r} igual ao de {antes.rsplit(':')[-1]}", sem_empate(x) == sem_empate(y), "respostas diferentes")


def modo_lab(op):
    import laboratorio as L
    os.environ["CACHE_SECONDS"] = "5"
    pasta = tempfile.mkdtemp(prefix="porassistir-lab-", dir=L.TEMP)
    lab = L.Lab(pasta, op.imagem)
    print(f"Subindo o laboratório em {pasta} …", flush=True)
    try:
        lab.subir()
        print(f"No ar: Jellyfin {lab.jf}, painel {lab.painel} (usuários chefe, comum, outro, volume; senha {L.SENHA})", flush=True)
        son, rad, lid = (Cliente(x.url, {"X-Api-Key": x.chave}) for x in (lab.sonarr, lab.radarr, lab.lidarr))
        contas = {n: (painel_entra(lab.painel, n, L.SENHA), Jellyfin(lab.jf, "v-" + n).entra(n, L.SENHA)) for n in ("chefe", "comum", "outro", "volume")}
        pc, jc = contas["comum"]
        ac = jc.acervo()
        ep = lambda s, t, n, ano=None: next(e for e in ac["Episode"].values() if e["SeriesName"] == s and (e["ParentIndexNumber"], e["IndexNumber"]) == (t, n)
                                            and (not ano or ac["Series"][e["SeriesId"]]["ProductionYear"] == ano))
        # Situação inicial do "comum": Beta toda vista, um episódio visto, outro pela metade.
        for e in [e for e in ac["Episode"].values() if e["SeriesName"] == "Beta"] + [ep("Alfa", 1, 1), ep("Repetida", 1, 1, 2020)]:
            jc.pede("POST", f"/UserPlayedItems/{e['Id']}?userId={jc.uid}")
        meio = ep("Alfa", 1, 2)
        toca = {"ItemId": meio["Id"], "PositionTicks": meio["RunTimeTicks"] * 4 // 10}
        jc.pede("POST", "/Sessions/Playing", {**toca, "PositionTicks": 0})
        jc.pede("POST", "/Sessions/Playing/Stopped", toca)
        time.sleep(6)
        with ThreadPoolExecutor(5) as ex:   # só leitura: as quatro contas e a tela ao mesmo tempo
            tela = ex.submit(confere_tela, lab.painel, lab.jf, "comum", L.SENHA, op.tela) if op.tela else None
            junta(ex.map(lambda x: confere_conta(x[0], *x[1], son, rad, lid, 14, 14), contas.items()))
            junta([tela.result()] if tela else [])

        print("O que muda, muda na tela", flush=True)
        g, alvo = "Mudança", ep("Repetida", 1, 2, 2020)
        ids = lambda rota, bloco: {id_jf(c) for c in pc.get(rota)[bloco]["items"]}
        tem = lambda: alvo["Id"] in ids("/api/sonarr", "arrived")
        anota(g, "antes de marcar, o episódio está na lista", tem())
        jc.pede("POST", f"/UserPlayedItems/{alvo['Id']}?userId={jc.uid}")
        t = espera(lambda: not tem(), 15)
        anota(g, "marcar como visto tira da lista", t is not None, "não saiu em 15 s" if t is None else "")
        jc.pede("DELETE", f"/UserPlayedItems/{alvo['Id']}?userId={jc.uid}")
        anota(g, "desmarcar traz de volta", espera(tem, 15) is not None, "não voltou em 15 s")
        toca = {"ItemId": alvo["Id"], "PositionTicks": alvo["RunTimeTicks"] // 2}
        jc.pede("POST", "/Sessions/Playing", toca)
        ve = lambda n: any(id_jf(c) == alvo["Id"] for c in contas[n][0].get("/api/jellyfin")["playing"]["items"])
        anota(g, "tocando agora aparece para a própria pessoa", espera(lambda: ve("comum"), 15) is not None)
        anota(g, "tocando agora aparece para o administrador", espera(lambda: ve("chefe"), 15) is not None)
        anota(g, "tocando agora NÃO aparece para outra pessoa", not ve("outro"))
        jc.pede("POST", "/Sessions/Playing/Stopped", toca)
        anota(g, "parar no meio aparece em 'continuar assistindo'", espera(lambda: alvo["Id"] in ids("/api/jellyfin", "resume"), 15) is not None)

        prova_ouvi(jc, pc, espera, "Já ouvi")
        confere_porta(lab.painel, contas["chefe"][0], [L.CHAVE_SONARR, L.CHAVE_RADARR, L.CHAVE_LIDARR, L.SENHA, lab.admin])
        res = next(s["id"] for s in lab.sonarr.series if s["title"] == "Reservada")
        c, _ = pc.pede("GET", f"/img/sonarr/{res}")
        anota("Segurança", "pessoa comum não obtém o pôster de série de biblioteca alheia", c != 200, "trocando o número em /img/sonarr/N, qualquer pessoa logada vê o pôster de tudo que está no Sonarr")
        anota("Segurança", "o painel só leu o Sonarr e o Radarr", not lab.sonarr.escritas and not lab.radarr.escritas)
        anota("Segurança", "o painel só leu o Lidarr", not lab.lidarr.escritas)
        disco = {n: next(d["id"] for d in lab.lidarr.discos if d["title"] == n) for n in ("Coletanea", "Disco Reservado", "Volume 001")}
        cod = [pc.pede("GET", f"/img/lidarr/{i}")[0] for i in disco.values()]
        anota("Segurança", "pessoa comum só obtém a capa de disco da biblioteca dela", cod == [200, 404, 404], str(cod))
        d = contas["outro"][0].get("/api/lidarr")
        anota("Lidarr", "sem acesso à biblioteca de música, nenhum disco", d["limited"] and d["arrived"] == {"items": [], "total": 0}, str(d)[:200])
        confere_sem_lidarr(lab, op.comparar, contas)

        print("Fonte fora do ar", flush=True)
        g, chefe = "Queda", contas["chefe"][0]
        lab.sonarr.fora = True
        time.sleep(6)
        cod = {r: chefe.pede("GET", "/api/" + r)[0] for r in ("jellyfin", "sonarr", "radarr")}
        anota(g, "Sonarr fora derruba só a seção dele", cod == {"jellyfin": 200, "sonarr": 502, "radarr": 200}, str(cod))
        lab.sonarr.fora = False
        anota(g, "Sonarr de volta, a seção volta", espera(lambda: chefe.pede("GET", "/api/sonarr")[0] == 200, 15) is not None)
        lab.lidarr.fora = True
        time.sleep(6)
        cod = {r: chefe.pede("GET", "/api/" + r)[0] for r in ("jellyfin", "music", "sonarr", "radarr", "lidarr")}
        anota(g, "Lidarr fora derruba só a parte dele", cod == {"jellyfin": 200, "music": 200, "sonarr": 200, "radarr": 200, "lidarr": 502}, str(cod))
        lab.lidarr.fora, lab.lidarr.vazio = False, True
        d = espera(lambda: chefe.pede("GET", "/api/lidarr")[0] == 200, 15) is not None and chefe.get("/api/lidarr")
        nada = {"items": [], "total": 0}
        anota(g, "Lidarr vazio: quatro listas vazias, e não erro", bool(d) and all(d[x] == nada for x in ("arrived", "downloading", "missing", "upcoming")), str(d)[:200])
        lab.lidarr.vazio = False
        velho = pc.pote._cookies.copy()
        pc.pede("POST", "/api/logout", {})
        pc.pote._cookies = velho
        anota("Segurança", "depois de sair, a sessão antiga não vale", espera(lambda: pc.pede("GET", "/api/me")[0] == 401, 15) is not None)
        if op.manter:
            input("Laboratório mantido no ar. Enter para continuar e destruir… ")
        lab.roda("kill", lab.nome + "-jf")
        time.sleep(6)
        c, d = chefe.pede("GET", "/api/sonarr")
        n = len((d.get("arrived") or {}).get("items") or []) if c == 200 else 0
        anota(g, "Jellyfin fora: Sonarr mostra o que chegou, com aviso", c == 200 and d["jellyfinDown"] and n > 0,
              f"HTTP {c}, {n} itens; a tela diz que mostra o que chegou, mas a lista vem vazia e aparece 'Tudo que chegou já foi visto'")
        c, d = chefe.pede("GET", "/api/lidarr")
        a = (d.get("arrived") or {}).get("items") or [] if c == 200 else []
        anota(g, "Jellyfin fora: Lidarr mostra o que chegou, abrindo no Lidarr", c == 200 and d["jellyfinDown"] and len(a) == 8 and all(x["opensIn"] == "lidarr" for x in a), f"HTTP {c}, {len(a)} discos")
        c, _ = chefe.pede("GET", "/api/jellyfin")
        anota(g, "Jellyfin fora: a seção dele avisa", c == 502, f"HTTP {c}")
        c, _ = chefe.pede("GET", "/api/music")
        anota(g, "Jellyfin fora: a música avisa, e não diz que acabou", c == 502, f"HTTP {c}")
    finally:
        lab.descer()


def procura(jf, textos):
    """Mostra o que o Jellyfin diz de um título: visto, onde parou, quando tocou, e se está em 'a seguir'."""
    a = jf.acervo()
    prox = {i["Id"] for i in jf.get("/Shows/NextUp", userId=jf.uid, enableResumable="false", limit=1000)["Items"]}
    for t in textos:
        for k, e in sorted(({**a["Episode"], **a["Movie"]}).items(), key=lambda x: (x[1].get("SeriesName", ""), x[1].get("ParentIndexNumber") or 0, x[1].get("IndexNumber") or 0)):
            if t.lower() in (e.get("SeriesName") or e["Name"]).lower():
                u = e["UserData"]
                pos = u.get("PlaybackPositionTicks", 0) * 100 / (e.get("RunTimeTicks") or 1)
                print(f"  {rotulo(e)}: visto={u['Played']} parou={pos:.0f}% vezes={u.get('PlayCount')} última={u.get('LastPlayedDate')}" + (" A SEGUIR" if k in prox else ""), flush=True)


def amb(nome, padrao=None):
    f = os.environ.get(nome + "_FILE")
    v = open(f).read().strip() if f else os.environ.get(nome, padrao)
    if v is None:
        raise SystemExit(f"falta a variável {nome} (ou {nome}_FILE)")
    return v


def modo_real(op):
    url, jf = amb("PAINEL_URL").rstrip("/"), Jellyfin(amb("JELLYFIN_URL"), "verificador-real")
    fontes = []
    for n in ("SONARR", "RADARR", "LIDARR"):
        fontes.append(Cliente(amb(n + "_URL"), {"X-Api-Key": amb(n + "_API_KEY")}) if os.environ.get(n + "_URL") else None)
    if os.environ.get("JELLYFIN_USER"):
        u, s = amb("JELLYFIN_USER"), amb("JELLYFIN_PASSWORD")
        painel = painel_entra(url, u, s)
        jf.entra(u, s)
    else:
        s = ""
        painel = Cliente(url)
        c1 = painel.pede("POST", "/api/quickconnect", {})[1]["code"]
        q = jf.pede("POST", "/QuickConnect/Initiate")[1]
        print(f"Aprove no Jellyfin (perfil → Quick Connect) os dois códigos: {c1} e {q['Code']}", flush=True)
        def aprovado(cli, metodo, rota, corpo, campo, valor):
            try:   # painel reiniciando ou proxy com erro no meio da espera: tenta de novo, não desiste
                r = cli.pede(metodo, rota, corpo)[1]
            except OSError:
                return False
            return isinstance(r, dict) and r.get(campo) == valor
        if espera(lambda: aprovado(painel, "POST", "/api/quickconnect/check", {}, "status", "ok"), 540, 2) is None \
           or espera(lambda: aprovado(jf, "GET", "/QuickConnect/Connect?" + urllib.parse.urlencode({"secret": q["Secret"]}), None, "Authenticated", True), 540, 2) is None:
            raise SystemExit("códigos vencidos sem aprovação")
        jf.pronto(jf.pede("POST", "/Users/AuthenticateWithQuickConnect", {"Secret": q["Secret"]})[1])
    try:
        junta([confere_conta("Conta", painel, jf, *fontes, int(amb("ARRIVAL_DAYS", "14")), int(amb("UPCOMING_DAYS", "14")))])
        procura(jf, op.procurar)
        confere_porta(url, painel, [f.cab["X-Api-Key"] for f in fontes if f] + [s])
    finally:   # não deixa sessão aberta na conta de ninguém
        painel.pede("POST", "/api/logout", {})
        jf.pede("POST", "/Sessions/Logout")


if __name__ == "__main__":
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("modo", choices=["lab", "real"])
    a.add_argument("--imagem", default="por-assistir-e-ouvir:latest", help="imagem do painel a testar (lab)")
    a.add_argument("--tela", metavar="PASTA", help="também testa no navegador e grava as capturas nesta pasta (lab; exige node, Chrome e playwright-core)")
    a.add_argument("--comparar", metavar="IMAGEM", help="versão anterior: prova que, sem o Lidarr, as respostas são idênticas às dela (lab)")
    a.add_argument("--manter", action="store_true", help="pausa antes de destruir o laboratório")
    a.add_argument("--procurar", action="append", default=[], metavar="TEXTO", help="mostra o estado de um título no Jellyfin (real); pode repetir")
    a.add_argument("--json", help="grava o resultado completo")
    op = a.parse_args()
    ini = time.time()
    (modo_lab if op.modo == "lab" else modo_real)(op)
    ruins = [r for r in resultados if r["ok"] is False]
    n = sum(r["ok"] is not None for r in resultados)
    if op.json:
        json.dump(resultados, open(op.json, "w"), ensure_ascii=False, indent=1)
    print(f"\n{n - len(ruins)} de {n} conferências batem ({time.time() - ini:.0f} s)")
    for r in ruins:
        print(f"  - [{r['grupo']}] {r['nome']}: {r['detalhe']}")
    print("REPROVADO" if ruins or not n else "APROVADO")
    sys.exit(bool(ruins or not n))
