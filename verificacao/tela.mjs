// Testa a TELA do painel num navegador de verdade; é chamado por `verificar.py lab --tela PASTA`.
// Compara o que está desenhado com o que a API do painel entregou, em três tamanhos e dois idiomas, e abre
// os links. Escreve uma linha JSON por conferência. As capturas servem para o olho humano.
// Dependência: playwright-core (NODE_PATH ou instalado ao lado) e um Chrome (CHROME, padrão google-chrome).
import { createRequire } from 'node:module';
const { chromium } = createRequire(process.env.PLAYWRIGHT_DIR ? process.env.PLAYWRIGHT_DIR + '/' : import.meta.url)('playwright-core');
const { PAINEL_URL: P, JELLYFIN_URL: J, USUARIO, SENHA, SAIDA } = process.env;
const diz = (nome, ok, detalhe = '') => console.log(JSON.stringify({ nome, ok: !!ok, detalhe: String(detalhe) }));
const nav = await chromium.launch({ executablePath: process.env.CHROME || '/usr/bin/google-chrome', headless: true });
const LISTAS = { series: ['jellyfin', 'series'], movies: ['jellyfin', 'movies'], resume: ['jellyfin', 'resume'], nextup: ['jellyfin', 'nextUp'], 'sonarr-arrived': ['sonarr', 'arrived'], 'radarr-arrived': ['radarr', 'arrived'], 'music-added': ['music', 'added'], 'music-unheard': ['music', 'unheard'] };

async function entrar(pg, lingua) {
  await pg.addInitScript(l => localStorage.setItem('lang', l), lingua);
  await pg.goto(P);
  await pg.fill('input[name=username]', USUARIO);
  await pg.fill('input[name=password]', SENHA);
  await pg.click('button[type=submit]');
  await pg.waitForSelector('#radarr-arrived', { timeout: 20000 });
  await pg.waitForSelector('#sonarr-arrived');
  await pg.waitForSelector('#music-unheard');
  await pg.waitForTimeout(300);
}

async function tamanho(nome, width, height, lingua) {
  const cx = await nav.newContext({ viewport: { width, height }, locale: lingua === 'pt' ? 'pt-BR' : 'en-US' });
  const pg = await cx.newPage(), erros = [];
  pg.on('pageerror', e => erros.push(e.message));
  pg.on('console', m => m.type() === 'error' && !/40[14]/.test(m.text()) && erros.push(m.text()));
  await entrar(pg, lingua);
  const r = await pg.evaluate(async listas => {
    const api = {};
    for (const s of ['jellyfin', 'music', 'sonarr', 'radarr', 'lidarr']) api[s] = await (await fetch('/api/' + s)).json();
    const cont = [];
    for (const [id, [s, b]] of Object.entries(listas)) {
      const n = id === 'music-added' ? api[s][b].items.length : api[s][b].total, el = document.querySelector(`#${id} h3 span`);
      if (n !== +(el?.textContent || 0)) cont.push(`${id}: tela ${el?.textContent}, API ${n}`);
    }
    const cortado = [...document.querySelectorAll('button, h1, h2, h3')].filter(e => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow !== 'visible').map(e => e.textContent);
    const solto = [...document.querySelector('main').childNodes].filter(x => x.nodeType === 3).map(x => x.textContent);
    return { cont, cortado, solto, lado: document.documentElement.scrollWidth - innerWidth, h1: document.querySelector('h1').textContent, lang: document.documentElement.lang,
      ve: api.jellyfin.unseenEpisodes, vf: api.jellyfin.unseenMovies,
      nd: api.music.added.items.length, no: api.music.unheardAlbums, nf: api.music.unheardTracks, nome: document.title + '|' + document.querySelector('.brand').textContent, marca: (b => b.scrollWidth - b.clientWidth)(document.querySelector('.brand')), resumo: document.querySelector('.hero p').textContent, faixa: document.querySelectorAll('.strip .day.past .poster.square').length,
      quadradas: [...document.querySelectorAll('#s-music .poster')].every(e => Math.abs(e.offsetWidth - e.offsetHeight) <= 1), visto: document.querySelectorAll('#music-unheard .seen').length, rotulo: document.querySelector('#music-unheard .seen')?.title, cartoes: document.querySelectorAll('#music-unheard li').length };
  }, LISTAS);
  diz(`${nome}: contagens da tela iguais às da API`, !r.cont.length, r.cont.join('; '));
  diz(`${nome}: título com os totais certos`, r.h1.includes(`${r.ve} `) && r.h1.includes(`${r.vf} `), r.h1);
  diz(`${nome}: resumo e linha do tempo com os discos`, r.nd > 0 && r.resumo.includes(`(${r.nd} `) && r.faixa === r.nd, `${r.resumo} | ${r.faixa} capas, ${r.nd} discos`);
  diz(`${nome}: capas de disco quadradas`, r.quadradas);
  diz(`${nome}: tudo que está por ouvir tem o botão "Já ouvi"`, r.visto > 0 && r.visto === r.cartoes && r.rotulo === (lingua === 'pt' ? 'Já ouvi' : 'Mark as listened'), `${r.visto} botões, ${r.cartoes} cartões, ${r.rotulo}`);
  diz(`${nome}: título com o que falta ouvir`, r.h1.includes(`${r.no} `) && r.h1.includes(`${r.nf} `) && /ouvir|listen/.test(r.h1), r.h1);
  diz(`${nome}: nome do painel na aba e no topo, sem corte`, r.nome === 'Por Assistir e Ouvir|Por Assistir e Ouvir' && r.marca <= 0, `${r.nome} ${r.marca}px`);
  diz(`${nome}: sem rolagem lateral`, r.lado <= 0, `${r.lado}px`);
  diz(`${nome}: nenhum texto cortado em botão ou título`, !r.cortado.length, r.cortado.join('; '));
  diz(`${nome}: nenhum texto solto fora das seções`, !r.solto.length, r.solto.join('|'));
  diz(`${nome}: idioma ${lingua}`, r.lang.startsWith(lingua), r.lang);
  diz(`${nome}: sem erro de JavaScript`, !erros.length, erros.slice(0, 3).join('; '));
  await pg.screenshot({ path: `${SAIDA}/${nome}.png`, fullPage: true });
  return { cx, pg };
}

async function links({ cx, pg }) {
  const alvos = await pg.evaluate(ls => ls.map(id => { const a = document.querySelector(`#${id} a[href*="details?id="]`); return a && { id, href: a.href, titulo: a.querySelector('b').textContent }; }).filter(Boolean), Object.keys(LISTAS));
  diz('há link do Jellyfin em todas as listas', alvos.length === Object.keys(LISTAS).length, alvos.map(a => a.id).join(', '));
  const jf = await cx.newPage();   // entra no Jellyfin como a pessoa faria
  await jf.goto(J + '/web/');
  await jf.waitForSelector('#txtManualName, .btnManual, .cardBox', { timeout: 30000 });
  if (!await jf.locator('#txtManualName').isVisible()) await jf.locator('.btnManual').click();
  await jf.fill('#txtManualName', USUARIO); await jf.fill('#txtManualPassword', SENHA);
  await jf.click('.manualLoginForm button[type=submit]');
  await jf.waitForURL(/home/, { timeout: 20000 });
  await Promise.all(alvos.map(async a => {
    const p = await cx.newPage();
    try {
      await p.goto(a.href);
      await p.waitForFunction(t => [...document.querySelectorAll('.itemName, .parentName, .detailPagePrimaryContainer h1, .detailPagePrimaryContainer h3')].some(e => e.offsetParent && e.textContent.includes(t)), a.titulo, { timeout: 20000 });
      diz(`o clique em ${a.id} abre "${a.titulo}" no Jellyfin`, true);
    } catch { diz(`o clique em ${a.id} abre "${a.titulo}" no Jellyfin`, false, await p.evaluate(() => document.body.innerText.slice(0, 150))); await p.screenshot({ path: `${SAIDA}/link-${a.id}.png` }); }
    await p.close();
  }));
}

try {
  const [pc] = await Promise.all([tamanho('notebook', 1440, 900, 'pt'), tamanho('ultrawide', 3440, 1440, 'en'), tamanho('celular', 390, 844, 'pt')]);
  await links(pc);
} finally { await nav.close(); }
