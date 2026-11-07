// The table renderer is a pure function of the state, so it is checked here without a browser.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { parseSet } from '../js/core/picrjson.js';
import { defaultSettings } from '../js/core/settings.js';
import { DEFAULT_SORT, noFilter } from '../js/core/rank.js';
import { view } from '../js/ui/view.js';

const { routes } = parseSet(readFileSync(new URL('./fixtures/alerts-demo.json', import.meta.url), 'utf8'));
routes.forEach((r, i) => { r.id = `r${i}`; });
const state = (o = {}) => ({
  settings: defaultSettings(), routes, sort: DEFAULT_SORT, filter: noFilter(), normView: 0, routeMode: 0,
  showBreakdown: false, alertsOpen: true, sel: null, ...o,
});
const count = (html, re) => (html.match(re) ?? []).length;

test('every route is a row, with a typical row above them', () => {
  const v = view(state());
  assert.equal(count(v.table, /<tr class="route/g), 21);
  assert.equal(count(v.table, /<tr class="typical"/g), 1);
  assert.equal(v.title, '21 routes');
  assert.match(v.alerts, /Alerts \(\d+\)/);
});

test('the typical row can be turned off and the selected route gets its detail', () => {
  assert.equal(count(view(state({ normView: 3 })).table, /class="typical"/g), 0);
  const v = view(state({ sel: 'r3', showBreakdown: true }));
  assert.equal(count(v.table, /class="detail"/g), 1);
  assert.match(v.table, /How the net pay is worked out/);
});

test('user text is escaped', () => {
  const evil = [{ id: 'x', pay: 10, miles: 5, duration: 3600000, deliveries: 1, vendor: '<img src=x onerror=alert(1)>', origin: '"><script>', postedAt: 1 }];
  const v = view(state({ routes: evil, sel: 'x' }));
  assert.equal(v.table.includes('<img'), false);
  assert.equal(v.table.includes('<script>'), false);
  assert.match(v.table, /&lt;img/);
});

const day = (ms) => ({ ...noFilter(), postedFrom: ms, postedTo: ms + 86399999, postedText: 'posted today' });

test('the filter says what is hidden, and an empty pool invites the first route', () => {
  assert.match(view(state({ filter: { ...noFilter(), maxDuration: 3600000 } })).title, /^duration under 1h:00m: \d+ of 21 routes$/);
  assert.match(view(state({ routes: [] })).table, /No routes yet.*Import/);
});

test('a date filter lists only routes posted in it, and counts the ones with no posted time', () => {
  const posted = routes.map((r, i) => ({ ...r, postedAt: i < 2 ? 1000 + i : i === 2 ? 0 : 9e12 }));
  const v = view(state({ routes: posted, filter: day(0) }));
  assert.equal(count(v.table, /<tr class="route/g), 2);
  assert.equal(v.title, 'posted today: 2 of 21 routes, 1 with no posted time hidden');
});

test('when no route is in the dates, the table says so and how to see them', () => {
  const v = view(state({ filter: day(5e15) }));
  assert.equal(count(v.table, /<tr class="route/g), 0);
  assert.match(v.table, /None of the 21 routes match \(posted today\)\. Choose other dates, or All dates/);
});
