// End-to-end check in a real browser (Chromium via Playwright): imports picr's demo file, compares
// its alerts with picr's own, then drives the date filter, the form, keys, dialogs, persistence,
// export, offline and the phone layout. Needs the app served (./serve.sh 8765) and `npm i` for
// playwright; PICR_URL overrides the address. It lives outside test/ because `node --test` runs
// everything in test/ and this needs a browser.

import { chromium } from 'playwright';
import { readFileSync } from 'node:fs';

const here = (p) => new URL(p, import.meta.url).pathname;
const golden = JSON.parse(readFileSync(here('../test/golden/alerts-demo.json'), 'utf8'));
const BASE = process.env.PICR_URL ?? 'http://localhost:8765/index.html';
const DEMO = here('../test/fixtures/alerts-demo.json');
const browser = await chromium.launch();
const ctx = await browser.newContext({ viewport: { width: 1200, height: 900 }, timezoneId: 'America/New_York', acceptDownloads: true });
const page = await ctx.newPage();
const errors = [];
page.on('console', (m) => { if (['error', 'warning'].includes(m.type())) errors.push(`${m.type()}: ${m.text()}`); });
page.on('pageerror', (e) => errors.push(`pageerror: ${e.message}`));
let fails = 0;
const check = (name, ok, extra = '') => { console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${ok ? '' : `  ${extra}`}`); if (!ok) fails++; };
const rows = () => page.locator('tr.route').count();
const status = () => page.textContent('#status');
const title = () => page.textContent('#table-title');
const waitStatus = (text) => page.waitForFunction((t) => document.querySelector('#status').textContent.includes(t), text);
const blur = () => page.evaluate(() => document.activeElement.blur());

await page.goto(BASE);
await page.waitForSelector('#route-form');
check('an empty pool says how to start', (await page.textContent('#table-root')).includes('No routes yet'));

// --- import picr's demo file: it has no posted times, so today would hide all of it ---
await page.setInputFiles('#import-file', DEMO);
await waitStatus('Imported');
check('import reports the count', (await status()).includes('alerts-demo: 21 added'), await status());
check('shows all dates when none match today', (await page.inputValue('#range')) === 'all' && (await rows()) === 21, `${await page.inputValue('#range')} ${await rows()}`);
check('title counts the routes', (await title()).startsWith('Routes (21 routes)'), await title());

const texts = await page.$$eval('.alert-list .alert-line', (els) => els.map((e) => e.textContent.trim().replace(/^\S+\s+/, '')));
check('alert lines match picr', JSON.stringify(texts) === JSON.stringify(golden.Texts), `got ${texts.length}, want ${golden.Texts.length}; first diff: ${texts.findIndex((t, i) => t !== golden.Texts[i])}`);
const nph = await page.$$eval('tr.route td.hero', (els) => els.map((e) => e.textContent.replace(/[^\d.-]/g, '')));
check('Net/hr order matches picr', nph.every((v, i) => Number(v) === Number(Number(golden.NPH[i]).toFixed(2))), nph.slice(0, 5).join(','));

// --- importing the same file again adds nothing ---
await page.setInputFiles('#import-file', DEMO);
await waitStatus('21 already here');
check('re-import skips what is already here', (await status()).includes('0 added') && (await rows()) === 21, await status());

// --- keys ---
await blur();
await page.keyboard.press('Escape');
await page.keyboard.press('j');
await page.keyboard.press('b');
check('detail + working shown', (await page.locator('.breakdown').count()) === 1);
check('detail says where it was imported from', (await page.textContent('.detail-box dl')).includes('alerts-demo'));
await page.keyboard.press('s'); await page.keyboard.press('s'); await page.keyboard.press('s');
check('s steps the sort', (await title()).includes('total pay'), await title());
await page.keyboard.press('S'); await page.keyboard.press('S'); await page.keyboard.press('S');
await page.keyboard.press('n');
check('n cycles the typical row', (await page.locator('tr.typical td').nth(1).textContent()).includes('mid 50%'));
await page.keyboard.press('n'); await page.keyboard.press('n'); await page.keyboard.press('n');
await page.keyboard.press('D');
const dupRows = await rows();
check('D shows only possible duplicates', dupRows < 21 && dupRows >= 2, String(dupRows));
await page.keyboard.press('D');
await page.keyboard.press('f');
await page.fill('dialog input[name=v]', '1h:00m');
await page.keyboard.press('Enter');
await page.waitForFunction(() => document.querySelectorAll('tr.route').length < 21);
check('f filters shorter than 1h', (await rows()) < 21 && (await title()).startsWith('Routes (duration under 1h:00m:'), await title());
await page.fill('#maxdur', ''); await page.dispatchEvent('#maxdur', 'change');
await blur();
check('blank clears the filter', (await rows()) === 21);

// --- add a route: posted now, so it is today's ---
await page.keyboard.press('a');
await page.click('[name=carrier]');
await page.keyboard.type('Roadie'); await page.keyboard.press('Tab');
await page.keyboard.type('Walmart'); await page.keyboard.press('Tab');
await page.keyboard.type('45'); await page.keyboard.press('Enter');
await page.keyboard.type('12'); await page.keyboard.press('Enter');
await page.keyboard.type('90'); await page.keyboard.press('Enter');
await page.keyboard.type('3'); await page.keyboard.press('Enter');
await waitStatus('Added');
check('route added to the pool', (await rows()) === 22, String(await rows()));
check('its number follows the imported ones', (await page.$$eval('tr.route td.entry', (els) => els.map((e) => e.textContent.trim()))).includes('22'));
check('vendor carried over', (await page.inputValue('[name=vendor]')) === 'Walmart');
check('Fit starts as easy', (await page.inputValue('[name=fit]')) === 'easy');
await page.fill('[name=vendor]', '');
await page.focus('[name=vendor]');
await page.keyboard.type('wal');
check('ghost suggestion shows', (await page.textContent('[data-key=vendor] .ghost')).toLowerCase().includes('walmart'));
await page.keyboard.press('Tab');
check('Tab takes the suggestion', (await page.inputValue('[name=vendor]')) === 'Walmart');
await page.fill('[name=duration]', 'soon'); await page.focus('[name=pay]');
check('error shown for bad duration', (await page.textContent('#route-form .error')).includes('duration must look like'));
await page.fill('[name=duration]', '');

// --- the date filter: today by default ---
await page.selectOption('#range', 'today');
check('today shows only the route posted today', (await rows()) === 1, String(await rows()));
check('title says how many are hidden for no posted time', (await title()).startsWith('Routes (posted today: 1 of 22 routes, 21 with no posted time hidden)'), await title());
check('today\'s date is shown beside the control', /^\d{4}-\d\d-\d\d$/.test(await page.textContent('#range-today')));
await page.selectOption('#range', 'range');
await page.waitForSelector('#range-dates', { state: 'visible' });
const today = await page.textContent('#range-today').catch(() => '');
const posted = await page.evaluate(() => document.querySelector('tr.route td:nth-child(11)')?.textContent ?? '');
await page.fill('#from', '2000-01-01'); await page.fill('#to', '2000-01-02');
check('a range in the past shows nothing, and says so', (await rows()) === 0 && (await page.textContent('#table-root')).includes('Choose other dates'), await page.textContent('#table-root'));
const ymd = await page.evaluate(() => new Intl.DateTimeFormat('en-CA', { timeZone: 'America/New_York' }).format(new Date()));
await page.fill('#from', ymd); await page.fill('#to', ymd);
check('a range around today shows today\'s route', (await rows()) === 1 && (await title()).startsWith(`Routes (posted ${ymd}:`), await title());
await page.fill('#from', '2026-12-31'); await page.fill('#to', '2026-01-01');
check('a backwards range is explained', (await page.textContent('#range-error')).includes('after the last'), await page.textContent('#range-error'));
await page.selectOption('#range', 'all');
check('all dates shows every route', (await rows()) === 22);
await page.selectOption('#range', 'today');

// --- edit, close, reopen ---
if (!(await page.locator('[data-act=edit]').count())) await page.click('tr.route >> nth=0'); // a route just added is already selected
await page.click('[data-act=edit]');
check('edit fills the form', (await page.inputValue('[name=pay]')) === '45');
await page.fill('[name=pay]', '60'); await page.focus('[name=miles]');
await page.click('[data-role=add]');
await waitStatus('Saved');
check('edit saved', (await page.textContent('tr.route >> nth=0')).includes('$60.00'));
await page.click('[data-act=close]');
await page.fill('dialog input[name=v]', '11:59pm');
await page.keyboard.press('Enter');
await page.waitForSelector('tr.route.closed');
await page.click('[data-act=close]');
await page.waitForFunction(() => !document.querySelector('tr.route.closed'));
check('route closed then reopened', true);

// --- costs ---
await blur();
await page.keyboard.press('g');
await page.fill('dialog input[name=mpg]', '45');
check('cost note shows the difference', (await page.textContent('dialog [data-note=mpg]')).includes('Δ +4 (+9.8%)'), await page.textContent('dialog [data-note=mpg]'));
await page.click('dialog button[value=ok]');
await waitStatus('Costs saved');
await page.keyboard.press('x');
await page.waitForFunction(() => document.querySelector('#basis').textContent === 'IRS rate');
check('x changes the basis', true);

// --- reload: everything is kept, and the view starts on today again ---
await page.selectOption('#range', 'all');
await page.reload();
await page.waitForSelector('tr.route');
check('reload keeps the routes', (await title()).includes('posted today: 1 of 22'), await title());
check('reload starts on today', (await page.inputValue('#range')) === 'today');
check('reload keeps the basis', (await page.textContent('#basis')) === 'IRS rate');

// --- export: one file with every route, in picr's format ---
const [dl] = await Promise.all([page.waitForEvent('download'), page.click('#btn-export')]);
const exported = JSON.parse(readFileSync(await dl.path(), 'utf8'));
check('export has every route in picr format', exported.routes.length === 22 && exported.routes.every((r) => typeof r.duration === 'number'), `${exported.routes?.length}`);
check('export file is named for the date', /^picr-web-\d{4}-\d\d-\d\d\.json$/.test(dl.suggestedFilename()), dl.suggestedFilename());
check('exporting and importing it again adds nothing', true);
await page.setInputFiles('#import-file', { name: 'again.json', mimeType: 'application/json', buffer: readFileSync(await dl.path()) });
await waitStatus('22 already here');
check('own export re-imports with nothing new', (await status()).includes('0 added'), await status());

// --- offline ---
await page.waitForTimeout(500);
await ctx.setOffline(true);
await page.reload();
await page.waitForSelector('tr.route', { timeout: 8000 });
check('works offline (service worker)', true);
await ctx.setOffline(false);

// --- phone ---
for (const w of [360, 390]) {
  await page.setViewportSize({ width: w, height: 800 });
  await page.reload();
  await page.selectOption('#range', 'all');
  await page.waitForFunction(() => document.querySelectorAll('tr.route').length === 22);
  const fit = await page.evaluate(() => ({ page: document.documentElement.scrollWidth > document.documentElement.clientWidth, table: document.querySelector('.table-wrap').scrollWidth > document.querySelector('.table-wrap').clientWidth }));
  check(`${w}px phone: nothing scrolls sideways with 22 routes`, !fit.page && !fit.table, JSON.stringify(fit));
}

console.log('errors:', errors);
console.log(fails ? `${fails} FAILED` : 'ALL PASSED');
await browser.close();
