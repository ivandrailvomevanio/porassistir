import { texts } from './i18n.js';

// A AGPL (seção 13) manda oferecer o código a quem usa pela rede. Quem publicar uma versão
// modificada tem de apontar este endereço para o código dela.
const SOURCE = 'https://github.com/ivandrailvomevanio/por-assistir-e-ouvir';
const root = document.getElementById('app');
const store = { get: k => { try { return localStorage.getItem(k); } catch { return null; } }, set: (k, v) => { try { localStorage.setItem(k, v); } catch { /* modo privado */ } } };
let lang = store.get('lang') || (navigator.language.toLowerCase().startsWith('pt') ? 'pt' : 'en');
let t = texts[lang];
const S = { config: null, me: null, data: {}, open: new Set(), at: null, centered: false };
let timer = 0, quickTimer = 0;

// Todo texto entra por textContent: título vindo das APIs nunca vira HTML.
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat(Infinity).filter(x => x != null && x !== false && x !== ''));
  return e;
}

async function api(path, body) {
  const r = await fetch('/api/' + path, body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(data.error || 'other'), { status: r.status, info: data });
  return data;
}

/* ---------- peças ---------- */
const isMusic = c => c.kind === 'album' || c.kind === 'track';
const pct = v => Math.max(0, Math.min(100, Math.round(v || 0)));

function poster(c, tag, who) {
  const box = h('span', { class: isMusic(c) ? 'poster square' : 'poster' }, h('span', { class: 'blank', 'aria-hidden': 'true' }, c.title));
  if (c.poster) {
    const img = h('img', { src: c.poster, alt: '', loading: 'lazy', decoding: 'async' });
    img.addEventListener('error', () => img.remove());
    box.append(img);
  }
  if (tag) box.append(h('span', { class: 'tag' }, tag));
  if (who) box.append(h('span', { class: 'tag who' }, who));
  if (c.progress > 0) {
    const i = h('i'); i.style.width = pct(c.progress) + '%';
    box.append(h('span', { class: 'bar' }, i));
  }
  return box;
}

const link = (c, cls, ...kids) => h('a', { class: cls, href: c.link, target: '_blank', rel: 'noopener', title: c.title + (c.name ? ` — ${c.name}` : '') }, kids,
  h('span', { class: 'sr' }, ` (${t.opens[c.opensIn] || ''})`));

function card(c, lines, tag, ids = own(c)) {
  return h('li', null, link(c, 'card', poster(c, tag, c.who), h('b', null, c.title),
    lines.filter(Boolean).map(l => Array.isArray(l) ? h('span', { class: 'm ' + l[1] }, l[0]) : h('span', { class: 'm' }, l))), ids?.length > 0 && seenButton(c, ids));
}

/* ---------- já vi ---------- */
const own = c => c.id ? [c.id] : [];
function seenButton(c, ids) {
  const what = c.title + (c.kind === 'episode' && ids.length === 1 ? ' ' + epName(c) : '');
  return h('button', { class: 'seen', type: 'button', title: isMusic(c) ? t.heard : t.seen, 'aria-label': `${isMusic(c) ? t.heard : t.seen}: ${what}`, onclick: ev => mark(ev.currentTarget, c, what, ids) }, '\u2713');
}
async function mark(btn, c, what, ids) {
  btn.disabled = true;
  try {
    const r = await api('seen', { ids });
    toast((isMusic(c) ? t.heardDone(what, r.items.length) : t.seenDone(what, r.items.length, c.kind === 'movie')) + (r.failed ? ' ' + t.seenPart(r.failed) : ''), r.items.length > 0 && (async () => {
      try { const u = await api('unseen', { items: r.items }); toast(u.failed ? t.seenPart(u.failed) : t.undone(what)); }
      catch (e) { if (!lost(e)) toast(t.seenFail); }
      refresh();
    }));
    refresh();
  } catch (e) { btn.disabled = false; if (!lost(e)) toast(t.seenFail); }
}
function lost(e) { if (e.status !== 401) return false; S.me = null; clearTimeout(timer); login(); return true; }
let toastTimer = 0;
function toast(text, undo) { // fora de #app: a tela é redesenhada, o aviso fica
  clearTimeout(toastTimer);
  document.querySelector('.toast')?.remove();
  const el = h('div', { class: 'toast', role: 'status' }, h('span', null, text), undo && h('button', { class: 'btn', type: 'button', onclick: ev => { ev.currentTarget.disabled = true; undo(); } }, t.undo));
  document.body.append(el);
  toastTimer = setTimeout(() => el.remove(), undo ? 20000 : 6000);
}

const row = (c, ...lines) => h('li', null, link(c, 'row', poster(c), h('span', null, h('b', null, c.title), lines.filter(Boolean).map(l => h('span', { class: 'm' }, l)))));

const epName = c => c.kind === 'episode' ? t.ep(c.season, c.episode) : isMusic(c) ? c.name || '' : (c.year ? String(c.year) : '');

// "T1 E3–E6, T2 E1": compacta números seguidos.
function epList(eps, max = 3) {
  const s = [...eps].sort((a, b) => a.season - b.season || a.episode - b.episode), out = [];
  for (const e of s) {
    const l = out.at(-1);
    if (l && l.season === e.season && e.episode - l.to <= 1) l.to = e.episode;
    else out.push({ season: e.season, from: e.episode, to: e.episode });
  }
  const text = out.slice(0, max).map(r => t.ep(r.season, r.from) + (r.to > r.from ? `–${r.to}` : '')).join(', ');
  const rest = out.slice(max).reduce((n, r) => n + r.to - r.from + 1, 0);
  return rest ? `${text} ${t.plus(rest)}` : text;
}

function groupBy(items, key) {
  const m = new Map();
  for (const c of items) { const k = key(c); m.has(k) ? m.get(k).push(c) : m.set(k, [c]); }
  return [...m.values()];
}
const titleKey = c => isMusic(c) ? c.link : `${c.kind}|${c.poster || c.title}|${c.kind === 'movie' ? c.link : ''}`;

const dayKey = d => { const x = new Date(d); return new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime(); };
function dayName(d) {
  const diff = Math.round((dayKey(d) - dayKey(Date.now())) / 864e5);
  if (diff === 0) return t.today;
  if (diff === -1) return t.yesterday;
  if (diff === 1) return t.tomorrow;
  return new Intl.DateTimeFormat(t.locale, { weekday: 'long' }).format(d);
}
const dayDate = d => new Intl.DateTimeFormat(t.locale, { day: 'numeric', month: 'short', ...(new Date(d).getFullYear() !== new Date().getFullYear() && { year: 'numeric' }) }).format(new Date(d));
const clock = d => new Intl.DateTimeFormat(t.locale, { hour: '2-digit', minute: '2-digit' }).format(new Date(d));

// Mostra duas fileiras e oferece o resto; quantas cabem depende da tela.
function list(id, items, total, draw, rows) {
  const width = root.clientWidth || innerWidth, rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
  const w = document.querySelector('.pair:not(.one)') && innerWidth >= 1900 && /^(sonarr|radarr)/.test(id) ? width / 2 : width;
  const cols = Math.max(1, Math.floor(w * .94 / (rows ? 21.6 * rem : (innerWidth <= 560 ? 7.15 : 11) * rem)));
  const limit = rows ? Math.max(4, cols * 3) : Math.max(6, cols * 2);
  const all = S.open.has(id), shown = all ? items : items.slice(0, limit);
  const out = [h('ul', { class: rows ? 'rows' : 'grid' }, shown.map(draw))];
  if (items.length > limit) out.push(h('button', { class: 'btn more', type: 'button', id: 'more-' + id, 'aria-expanded': String(all), onclick: () => {
    all ? S.open.delete(id) : S.open.add(id); render(); document.getElementById('more-' + id)?.focus();
  } }, all ? t.less : t.more(items.length - limit)));
  if (all && total > items.length) out.push(h('p', { class: 'empty more' }, t.capped(items.length, total)));
  return out;
}

function block(id, title, b, draw, { empty, count, hide, group, rows } = {}) {
  if (hide && b && !b.items.length) return null;
  const items = b ? (group ? group(b.items) : b.items) : [];
  const el = h('div', { class: 'block', id }, h('h3', null, title, b && b.total > 0 && h('span', null, String(count ?? b.total))),
    !b ? h('p', { class: 'empty' }, t.blockFail) : items.length ? list(id, items, group ? 0 : b.total, draw, rows) : h('p', { class: 'empty' }, empty));
  el.style.setProperty('--n', Math.min(Math.max(items.length, 2), 16));
  return el;
}
const lanes = (...b) => h('div', { class: 'lanes' }, b);

const notice = ([title, text], soft) => h('div', { class: 'notice' + (soft ? ' soft' : ''), role: 'status' }, h('b', null, title), text);
const failure = (d, name) => notice((t.fail[d.error] || t.fail.unreachable)(name, d.code));
const skeleton = () => h('ul', { class: 'grid skel block', 'aria-hidden': 'true' }, Array.from({ length: 6 }, () => h('li', null, h('span', { class: 'poster' }))));

function source(id, title, name, body) {
  const d = S.data[id];
  return h('section', { class: 'source', id: 's-' + id }, h('header', null, h('h2', null, title), h('span', null, t.from(name))),
    !d ? skeleton() : d.error ? failure(d, name) : body(d));
}

/* ---------- seções ---------- */
function downloadLines(c) {
  const warn = c.status === 'blocked' ? 'bad' : c.status === 'stalled' ? 'warn' : '';
  return [c.kind === 'episode' ? (c.count > 1 ? `${t.season(c.season)}, ${t.eps(c.count)}` : epName(c)) : epName(c),
    [`${t.status[c.status] || c.status}${c.status === 'downloading' ? ` ${pct(c.progress)}%` : ''}`, warn || 'hot'], c.timeLeft && t.timeLeft(niceTime(c.timeLeft))];
}
function niceTime(s) { // "1.02:03:04" ou "02:03:04"
  const m = /^(?:(\d+)\.)?(\d+):(\d+):/.exec(s); if (!m) return s;
  const d = +(m[1] || 0), hr = +m[2], mi = +m[3];
  return d ? `${d} d ${hr} h` : hr ? `${hr} h ${mi} min` : `${Math.max(1, mi)} min`;
}
const seenLine = c => c.seen === 'absent' ? [t.absent, 'warn'] : c.seen === 'unknown' ? [t.unknown, 'warn'] : null;

function arrivedCard(g) {
  const c = g[0], absent = g.find(x => x.seen !== 'no');
  return card(c, [c.kind === 'episode' ? epList(g) : epName(c), dayName(new Date(c.date)) + ', ' + dayDate(c.date), absent && seenLine(absent)], g.length > 1 ? String(g.length) : '', g.flatMap(own));
}

// Série com episódio pela metade já está em "Continuar assistindo": sugerir outro
// episódio dela ao lado (muitas vezes o primeiro) só confunde.
function notStarted(d) {
  if (!d.nextUp || !d.resume) return d.nextUp;
  const half = new Set(d.resume.items.filter(c => c.kind === 'episode').map(c => c.title));
  const items = d.nextUp.items.filter(c => !half.has(c.title));
  return { items, total: d.nextUp.total - (d.nextUp.items.length - items.length) };
}

const jellyfin = () => source('jellyfin', t.jellyfin, 'Jellyfin', d => [
  lanes(d.playing && block('playing', t.playing, d.playing, c => card(c, [epName(c), c.where && t.on(c.where), c.paused && t.paused], '', []), { hide: true }),
  block('resume', t.resume, d.resume, c => card(c, [epName(c), t.watched(pct(c.progress))]), { hide: true }),
  block('nextup', t.nextUp, notStarted(d), c => card(c, [epName(c), c.name]), { hide: true })),
  block('series', t.seriesUnseen, d.series, c => card(c, [t.left(c.unseen), c.new?.length && [(c.new.length > 1 ? t.areNew : t.isNew)(epList(c.new, 2)), 'hot']], c.unseen > 0 ? String(c.unseen) : ''), { empty: t.none.series }),
  block('movies', t.moviesUnseen, d.movies, c => card(c, [epName(c), isRecent(c) && [t.new, 'hot']]), { empty: t.none.movies }),
]);
const isRecent = c => c.date && Date.now() - new Date(c.date) < S.config.arrivalDays * 864e5;

const arrNotes = d => [d.jellyfinDown && notice(d.arrived ? t.jfDown : t.jfDownLimited, true), d.limited && h('p', { class: 'empty block' }, t.limited)];

const sonarr = () => source('sonarr', t.series, 'Sonarr', d => [arrNotes(d),
  lanes(block('sonarr-arrived', t.arrived, d.arrived, arrivedCard, { empty: t.none.arrived, group: i => groupBy(i, c => titleKey(c) + c.seen) }),
    !d.limited && block('sonarr-down', t.downloading, d.downloading, c => card(c, downloadLines(c)), { empty: t.none.downloading })),
  !d.limited && [
    block('sonarr-next', t.upcoming, d.upcoming, c => row(c, `${epName(c)}${c.name ? ', ' + c.name : ''}`, `${dayName(new Date(c.date))}, ${dayDate(c.date)}, ${clock(c.date)}`), { empty: t.none.upcoming, rows: true }),
    block('sonarr-missing', t.missingEps, d.missing, g => row(g[0], epList(g, 4)), { empty: t.none.missing, rows: true, group: i => groupBy(i, titleKey) }),
  ]]);

const radarr = () => source('radarr', t.movies, 'Radarr', d => [arrNotes(d),
  lanes(block('radarr-arrived', t.arrived, d.arrived, c => arrivedCard([c]), { empty: t.none.arrived }),
    !d.limited && block('radarr-down', t.downloading, d.downloading, c => card(c, downloadLines(c)), { empty: t.none.downloading })),
  !d.limited && [
    block('radarr-missing', t.missingMovies, d.missing, c => row(c, epName(c), c.released ? t.released : t.notReleased), { empty: t.none.missing, rows: true }),
  ]]);

const tracks = c => c.have < c.tracks ? t.tracksOf(c.have, c.tracks) : t.tracks(c.tracks);
// O disco que está nos dois vem do Jellyfin; do Lidarr entra só o que ainda não chegou lá.
const recentMusic = () => {
  const m = S.data.music?.added, l = S.data.lidarr?.arrived;
  if (!m) return l;
  const extra = (l?.items || []).filter(c => c.opensIn === 'lidarr');
  return { total: m.total + extra.length, items: [...m.items, ...extra].sort((a, b) => new Date(b.date) - new Date(a.date)) };
};
const hasMusic = () => S.data.music?.library || (S.data.music?.error && store.get('music') === '1');
const discCard = c => card(c, [c.name, c.have > 0 && tracks(c), c.date && dayName(new Date(c.date)) + ', ' + dayDate(c.date), c.seen === 'absent' && seenLine(c)], '', c.seen === 'no' ? own(c) : []);

// Uma seção para as duas origens: se uma cai, a outra continua.
function music() {
  const lib = hasMusic(), arr = S.config.lidarr;
  if (!lib && !arr) return null;
  const m = S.data.music, l = S.data.lidarr, ok = l && !l.error, recent = recentMusic(), full = arr && ok && !l.limited;
  const waiting = (!m && !l) || (lib && !m);
  return h('section', { class: 'source', id: 's-music' }, h('header', null, h('h2', null, t.music), h('span', null, t.from(lib ? 'Jellyfin' : 'Lidarr') + (lib && arr ? ' ' + t.andFrom('Lidarr') : ''))),
    waiting ? skeleton() : [
      m?.error && lib && failure(m, 'Jellyfin'), arr && l?.error && failure(l, 'Lidarr'), !m?.error && ok && l.jellyfinDown && notice(l.arrived ? t.jfDownMusic : t.jfDownLimited, true), ok && l.limited && !lib && h('p', { class: 'empty block' }, t.limited),
      lanes((recent || !m?.error) && block('music-added', lib && !m?.error ? t.musicAdded : t.albumsArrived, recent, discCard, { empty: t.none.music, count: recent?.items.length }),
        full && block('music-down', t.downloading, l.downloading, c => card(c, downloadLines(c)), { empty: t.none.downloading })),
      m?.library && [block('music-unheard', t.unheard, m.unheard, discCard, { empty: t.none.unheard }), h('p', { class: 'empty note' }, t.heardNote)],
      full && [
        block('music-next', t.releases, l.upcoming, c => row(c, c.name, `${dayName(new Date(c.date))}, ${dayDate(c.date)}`), { empty: t.none.upcoming, rows: true }),
        block('music-missing', t.missingAlbums, l.missing, c => row(c, [c.name, c.year].filter(Boolean).join(', '), c.have > 0 && t.tracksOf(c.have, c.tracks)), { empty: t.none.missing, rows: true }),
      ]]);
}

/* ---------- resumo e linha do tempo ---------- */
function sources() { return ['jellyfin', 'music', S.config.sonarr && 'sonarr', S.config.radarr && 'radarr', S.config.lidarr && 'lidarr'].filter(Boolean); }

function arrivals() { // null = ainda não dá para saber
  // Sem Sonarr nem Radarr, filmes e episódios novos vêm do próprio Jellyfin.
  const video = S.config.sonarr || S.config.radarr;
  const got = [!video && S.data.jellyfin?.recent?.items, S.data.sonarr?.arrived?.items, S.data.radarr?.arrived?.items, (S.data.music?.library || S.data.lidarr?.arrived) && recentMusic()?.items.filter(isRecent)].filter(Boolean);
  return got.length ? got.flat() : null;
}
function downloads() {
  const got = sources().map(k => S.data[k]?.downloading?.items).filter(Boolean);
  return got.length ? got.flat() : null;
}

// O que dá para retomar agora: primeiro o que ficou pela metade, senão o próximo episódio.
function featured(j) {
  const half = j.resume?.items[0], c = half || j.nextUp?.items[0];
  if (!c) return null;
  return h('section', { class: 'feat' }, poster(c), h('div', null, h('small', null, half ? t.keepOn : t.nextUp), h('h2', null, c.title),
    h('small', null, [epName(c), half ? t.watched(pct(c.progress)) : c.name].filter(Boolean).join(', ')),
    h('a', { class: 'btn main', href: c.link, target: '_blank', rel: 'noopener' }, half ? t.keepOnBtn : t.watchBtn)));
}

function hero() {
  const j = S.data.jellyfin, ok = j && !j.error, e = ok ? j.unseenEpisodes : null, m = ok ? j.unseenMovies : null;
  const parts = [e > 0 && h('a', { href: '#series' }, t.eps(e)), m > 0 && h('a', { href: '#movies' }, t.films(m))].filter(Boolean);
  const mu = S.data.music, na = mu?.unheardAlbums, nt = mu?.unheardTracks;
  const hear = [na > 0 && h('a', { href: '#music-unheard' }, t.albums(na)), na > 0 && nt > 0 && t.headline[0], nt > 0 && h('a', { href: '#music-unheard' }, t.tracks(nt))].filter(Boolean);
  if (parts.length && hear.length) hear.push(t.headline[3]);
  const done = e === 0 && m === 0 && mu && !mu.error && !hear.length;
  let title;
  if (!j) title = t.loadingTitle;
  else if (parts.length) title = [parts[0], parts[1] && t.headline[0], parts[1], t.headline[1], hear.length && [t.headline[2], hear], '.'].flat(9).filter(Boolean);
  else if (hear.length) title = [hear, t.headline[3], '.'].flat(9);
  else title = done ? t.allDone : t.unknownTotal;
  const a = arrivals(), d = downloads(), discs = a?.filter(isMusic).length;
  const sub = [a && t.arrivedSub(a.length, S.config.arrivalDays) + (discs ? ` (${t.albums(discs)})` : ''), d && t.downSub(d.length)].filter(Boolean).join(', ');
  const el = h('div', { class: 'hero' }, h('div', null, h('h1', null, title), done && !discs ? h('p', null, t.allDoneSub) : sub && h('p', null, sub + '.')), ok && featured(j));
  const art = ok && (j.resume?.items[0] || j.nextUp?.items[0])?.poster;
  if (art) { el.classList.add('art'); el.style.setProperty('--art', `url("${art.replace(/["\\\n]/g, encodeURIComponent)}")`); }
  return el;
}

const mini = (g, second) => h('li', null, link(g[0], 'mini', poster(g[0], g.length > 1 ? String(g.length) : ''), h('span', { class: 'cap' }, g[0].title), h('span', { class: 'cap' }, second)));

function strip() {
  const a = arrivals(), d = downloads(), next = [...(S.data.sonarr?.upcoming?.items || []), ...(S.data.lidarr?.upcoming?.items || [])];
  if (!a && !d) return null;
  const days = (items, cls, rev) => {
    const g = groupBy(items, c => dayKey(c.date)).sort((x, y) => dayKey(x[0].date) - dayKey(y[0].date));
    return g.map(list => h('section', { class: 'day ' + cls }, h('h3', null, cap(dayName(new Date(list[0].date))), h('small', null, dayDate(list[0].date))),
      h('ul', null, groupBy(list, titleKey).map(x => mini(x, x[0].kind === 'episode' ? epList(x, 1) : epName(x[0]))))));
  };
  const el = h('div', { class: 'strip', tabindex: '0', role: 'region', 'aria-label': t.timeline },
    days(a || [], 'past'),
    !(d && !d.length) && sources().length > 2 && !sources().some(k => S.data[k]?.limited) && h('section', { class: 'day now' }, h('h3', null, t.now, h('small', null, dayDate(Date.now()))),
      d?.length ? h('ul', null, d.slice(0, 8).map(c => mini([c], c.status === 'downloading' ? pct(c.progress) + '%' : t.status[c.status]))) : h('p', null, t.noDown)),
    days(next, 'next'));
  return el;
}
const cap = s => s[0].toUpperCase() + s.slice(1);

function topbar() {
  return h('div', { class: 'top' }, h('span', { class: 'brand' }, h('img', { src: '/icon.svg', alt: '' }), t.brand),
    S.me && [S.at && h('span', { class: 'stamp' }, `${S.me.name}. ${t.updated(clock(S.at))}`), h('button', { class: 'btn plain', type: 'button', onclick: () => refresh() }, t.refresh)],
    h('button', { class: 'btn plain', type: 'button', lang: lang === 'pt' ? 'en' : 'pt-BR', onclick: switchLang }, t.other),
    S.me && h('button', { class: 'btn plain', type: 'button', onclick: logout }, t.logout));
}

const foot = () => h('footer', { class: 'foot' }, S.config && `${t.version(S.config.version)}. `, `${t.legal} `, h('a', { href: SOURCE, target: '_blank', rel: 'noopener' }, t.source));

function render() {
  if (!S.me) return;
  const old = document.querySelector('.strip'), x = old?.scrollLeft;
  const two = S.config.sonarr && S.config.radarr;
  root.replaceChildren(h('header', null, topbar()), h('main', null,
    hero(), strip(), S.config.problems?.length > 0 && S.me.admin && h('div', { class: 'source' }, notice([t.problems, S.config.problems.join(' · ')], true)),
    jellyfin(), h('div', { class: 'pair' + (two ? '' : ' one') }, S.config.sonarr && sonarr(), S.config.radarr && radarr()), music()),
    foot());
  const now = document.querySelector('.strip');
  if (!now) return;
  const mark = now.querySelector('.day.now') || [...now.querySelectorAll('.day.past')].at(-1);
  const loaded = sources().every(k => S.data[k]);
  // Abre com "agora" à direita e o que chegou por último ao lado, mesmo no celular.
  if (!S.centered && mark) { now.scrollLeft = mark.offsetLeft + mark.offsetWidth + 24 - now.clientWidth; S.centered = loaded; }
  else if (x != null) now.scrollLeft = x;
}

/* ---------- ciclo ---------- */
async function load(k) {
  let d;
  try { d = await api(k); } catch (e) {
    if (e.status === 401) { S.me = null; clearTimeout(timer); login(); return; }
    d = { error: e.message, code: e.info?.code };
  }
  if (!S.me) return;
  const same = JSON.stringify(d) === JSON.stringify(S.data[k]);
  S.data[k] = d;
  if (k === 'music' && !d.error) store.set('music', d.library ? '1' : '0');
  if (!same) keepFocus(render);
}
function keepFocus(f) {
  const a = document.activeElement, id = a?.id, href = a?.getAttribute?.('href'), box = a?.closest?.('.block')?.id;
  f();
  if (id) document.getElementById(id)?.focus({ preventScroll: true });
  else if (href) document.querySelector(`${box ? '#' + box + ' ' : ''}a[href="${CSS.escape(href)}"]`)?.focus({ preventScroll: true });
}
async function refresh() {
  clearTimeout(timer);
  await Promise.all(sources().map(load));
  if (!S.me) return;
  S.at = Date.now();
  const s = document.querySelector('.stamp');
  if (s) s.textContent = `${S.me.name}. ${t.updated(clock(S.at))}`; else keepFocus(render);
  timer = setTimeout(() => document.hidden ? (timer = 0) : refresh(), 60000);
}
document.addEventListener('visibilitychange', () => { if (!document.hidden && S.me && S.at && Date.now() - S.at > 55000) refresh(); });
let wide = innerWidth, rz = 0;
addEventListener('resize', () => { if (innerWidth === wide) return; wide = innerWidth; clearTimeout(rz); rz = setTimeout(() => keepFocus(render), 150); });

function applyLang() { t = texts[lang]; document.documentElement.lang = t.locale; document.title = t.title; }
function switchLang() { lang = lang === 'pt' ? 'en' : 'pt'; store.set('lang', lang); applyLang(); S.me ? render() : S.view(); }
async function logout() { try { await api('logout', {}); } catch { /* o cookie some de qualquer forma */ } location.reload(); }

/* ---------- entrada e configuração ---------- */
function gate(...kids) { clearTimeout(quickTimer); root.replaceChildren(h('div', { class: 'gate' }, topbar(), h('main', null, kids), foot())); }
const intro = () => h('div', null, h('h1', null, t.loginTitle), h('p', { class: 'lead' }, t.loginLead));
const errText = e => t.errs[e] || t.errs.other;

function login(error) {
  S.view = () => login();
  const err = h('p', { class: 'err', role: 'alert' }, error ? errText(error) : '');
  const user = h('input', { name: 'username', autocomplete: 'username', autocapitalize: 'none', spellcheck: 'false', required: true });
  const pass = h('input', { name: 'password', type: 'password', autocomplete: 'current-password' });
  const go = h('button', { class: 'btn main', type: 'submit' }, t.enter);
  gate(intro(), h('form', { onsubmit: async ev => {
    ev.preventDefault(); go.disabled = true; go.textContent = t.entering; err.textContent = '';
    try { await api('login', { username: user.value, password: pass.value }); await start(); }
    catch (e) { pass.value = ''; err.textContent = errText(e.message); go.disabled = false; go.textContent = t.enter; pass.focus(); }
  } }, h('label', null, t.user, user), h('label', null, t.pass, pass), err, go,
  S.config.quickConnect && h('button', { class: 'btn', type: 'button', onclick: quick }, t.quick)));
}

async function quick() {
  let code;
  try { ({ code } = await api('quickconnect', {})); } catch (e) { return login(e.message); }
  S.view = () => login();
  gate(intro(), h('div', { class: 'panel' }, h('p', null, t.quickHow), h('p', { class: 'code' }, code), h('p', { class: 'lead', role: 'status' }, t.quickWait),
    h('button', { class: 'btn', type: 'button', onclick: () => login() }, t.back)));
  const poll = async () => {
    try { const r = await api('quickconnect/check', {}); if (r.status === 'ok') return start(); }
    catch (e) { if (e.message === 'expired') return login('expired'); }
    quickTimer = setTimeout(poll, 3000);
  };
  quickTimer = setTimeout(poll, 3000);
}

function setup() {
  S.view = setup;
  gate(h('div', { class: 'setup' }, h('h1', null, t.setupTitle), h('p', { class: 'lead' }, t.setupLead), h('ul', null, S.config.problems.map(p => h('li', null, p)))));
}
function offline() {
  S.view = offline;
  gate(h('div', { class: 'setup' }, h('h1', null, t.offline), h('p', { class: 'lead' }, h('button', { class: 'btn main', type: 'button', onclick: start }, t.retry))));
}

async function start() {
  clearTimeout(quickTimer);
  try { S.config = await api('config'); } catch { return offline(); }
  if (!S.config.ready) return setup();
  try { S.me = await api('me'); } catch (e) { return e.status === 401 ? login() : login('unreachable'); }
  S.data = {}; S.centered = false;
  render(); refresh();
}
applyLang();
start();
