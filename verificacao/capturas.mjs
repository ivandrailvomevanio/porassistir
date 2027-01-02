// Navegador da demonstração (chamado por demonstracao.py).
//   posteres PASTA   transforma cada .svg da pasta em .jpg, no tamanho do desenho
//   telas PASTA      entra no painel e grava as capturas da documentação
// Usa o mesmo PLAYWRIGHT_DIR e CHROME do tela.mjs. PNG do Chrome não leva metadado de quem gerou.
import { createRequire } from 'node:module';
import { readdirSync, readFileSync } from 'node:fs';
const { chromium } = createRequire(process.env.PLAYWRIGHT_DIR ? process.env.PLAYWRIGHT_DIR + '/' : import.meta.url)('playwright-core');
const [modo, pasta] = process.argv.slice(2);
const nav = await chromium.launch({ executablePath: process.env.CHROME || '/usr/bin/google-chrome', headless: true });

if (modo === 'posteres') {
  const pg = await nav.newPage({ viewport: { width: 400, height: 600 } });
  for (const f of readdirSync(pasta).filter(f => f.endsWith('.svg'))) {
    await pg.setContent(`<style>body{margin:0}svg{display:block}</style>${readFileSync(`${pasta}/${f}`, 'utf8')}`);
    await pg.locator('svg').screenshot({ path: `${pasta}/${f.slice(0, -4)}.jpg`, quality: 90, type: 'jpeg' });
  }
} else {
  const { PAINEL_URL: P, USUARIO, SENHA, LINGUA: l } = process.env;
  const abre = async (width, height, escala, celular) => {
    const cx = await nav.newContext({ viewport: { width, height }, deviceScaleFactor: escala, isMobile: !!celular, locale: l === 'pt' ? 'pt-BR' : 'en-US' });
    const pg = await cx.newPage();
    await pg.goto(P);
    await pg.waitForSelector('input[name=username]');
    return pg;
  };
  const entra = async pg => {
    await pg.fill('input[name=username]', USUARIO);
    await pg.fill('input[name=password]', SENHA);
    await pg.click('button[type=submit]');
    await pg.waitForSelector('#radarr-arrived');
    await pg.waitForSelector('#sonarr-arrived');
    await pg.waitForSelector('#music-unheard');
    await pg.evaluate(() => Promise.all([...document.images].map(i => { i.loading = 'eager'; return i.decode().catch(() => {}); })));
    await pg.mouse.move(0, 0); // tira o destaque do cartão que ficou embaixo do cursor
    await pg.waitForTimeout(400);
  };
  const foto = (pg, nome, o = {}) => pg.screenshot({ path: `${pasta}/${nome}-${l}.png`, ...o });
  const pc = await abre(1440, 900, 1);
  await foto(pc, 'entrada');
  await entra(pc);
  await foto(pc, 'painel');
  await foto(pc, 'painel-inteiro', { fullPage: true });
  await pc.locator('#s-music').evaluate(e => scrollTo(0, e.offsetTop));
  await pc.waitForTimeout(400);
  await foto(pc, 'musica');
  await pc.locator('#movies .seen').first().click();
  await pc.waitForSelector('.toast button');
  await pc.locator('#movies').scrollIntoViewIfNeeded();
  await pc.waitForTimeout(500);
  await foto(pc, 'ja-vi');
  const cel = await abre(390, 844, 2, true);
  await entra(cel);
  await foto(cel, 'celular');
}
await nav.close();
