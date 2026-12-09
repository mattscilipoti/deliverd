// Checks the port against picr itself. test/golden/alerts-demo.json is what picr's Go code
// (Ranked, Warnings, RowBadges, TopBy, TiebreakAffected, statsOf) produces for
// test/fixtures/alerts-demo.json with the default settings; the JS must give the same answers.
// To regenerate it, run a Go test in a copy of picr/ that dumps those values.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { parseSet, serializeSet } from '../js/core/picrjson.js';
import { defaultSettings, netPerHour } from '../js/core/settings.js';
import { Sort, tableColumns } from '../js/core/columns.js';
import { ranked, topBy, tiebreakAffected, noFilter } from '../js/core/rank.js';
import { warnings, rowAlerts, rowBadges, Alert } from '../js/core/alerts.js';
import { statsOf, normText } from '../js/core/stats.js';

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const { routes } = parseSet(read('./fixtures/alerts-demo.json'));
const golden = JSON.parse(read('./golden/alerts-demo.json'));
const s = defaultSettings();
const order = ranked(routes, Sort.NetPerHour, noFilter(), s);
const ws = warnings(routes, order, s);

test('ranking matches picr', () => {
  assert.deepEqual(order, golden.Order);
  assert.deepEqual(order.map((i) => netPerHour(s, routes[i]).toFixed(4)), golden.NPH);
});

test('warning texts, kinds and colours match picr, in the same order', () => {
  assert.deepEqual(ws.map((w) => w.text), golden.Texts);
  assert.deepEqual(ws.map((w) => w.kind), golden.Kinds);
  assert.deepEqual(ws.map((w) => w.level), golden.Levels);
});

test('the alerts column shows the same badges', () => {
  const got = {};
  for (const [pos, kinds] of rowAlerts(ws)) {
    got[pos] = rowBadges(routes[order[pos - 1]], kinds, s).map((b) => `${b.text}/${b.level}`).join(' ') + ' ';
  }
  assert.deepEqual(got, golden.Badges);
});

test('top-three marks and tie-break stars match picr', () => {
  assert.deepEqual(Object.fromEntries(topBy(routes, Sort.NetPerHour, noFilter(), s)), golden.Top);
  assert.deepEqual([...tiebreakAffected(routes, order, Sort.NetPerHour, s)].sort((a, b) => a - b), [...(golden.Ties ?? [])].sort((a, b) => a - b));
});

test('the typical-values row matches picr in each view', () => {
  const got = tableColumns(s).map((c) => {
    const st = statsOf(routes.map((r) => c.num(r)));
    return `${c.name}: ${normText(0, st, c.format, 99)} | ${normText(1, st, c.format, 99)} | ${normText(2, st, c.format, 99)}`;
  });
  assert.deepEqual(got, golden.Norm);
});

test('the demo has an example of every alert', () => {
  const kinds = new Set(ws.map((w) => w.kind));
  for (const [name, k] of Object.entries(Alert)) assert.ok(kinds.has(k), `no ${name} alert in the demo`);
});

test('a set survives a round trip through picr\'s file format', () => {
  const again = parseSet(serializeSet('alerts-demo', routes));
  assert.deepEqual(again.routes, routes);
  assert.equal(again.name, 'alerts-demo');
});
