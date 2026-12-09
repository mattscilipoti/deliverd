// Settings maths, closing at the end of the day, form normalisation, ranking rules, suggestions.
import test from 'node:test';
import assert from 'node:assert/strict';
import { MIN, HOUR, Fit, fixed } from '../js/core/parse.js';
import { defaultSettings, Basis, net, netPerHour, cost, staleWarning, costNotes, nextBasis, validateSettings, markSetByHand } from '../js/core/settings.js';
import { autoClose, autoClosed, travelKept, nextEntry, numberEntries } from '../js/core/route.js';
import { zoned } from '../js/core/zone.js';
import { normalizeField, routeFromForm, formFromRoute } from '../js/core/formnorm.js';
import { ranked, noFilter, topBy } from '../js/core/rank.js';
import { Sort } from '../js/core/columns.js';
import { rankValues, suggestion, mergeDistinct, latestCarrier } from '../js/core/suggest.js';
import { breakdown } from '../js/core/breakdown.js';

const TZ = 'America/New_York';
const s = defaultSettings();
const route = (o = {}) => ({ pay: 45, miles: 20, duration: 90 * MIN, deliveries: 3, ...o });

test('fixed rounds halves to even like Go', () => {
  assert.equal(fixed(14.5, 0), '14');
  assert.equal(fixed(15.5, 0), '16');
  assert.equal(fixed(0.125, 2), '0.12');
  assert.equal(fixed(2.675, 2), '2.67'); // not a tie in binary: same as toFixed
  assert.equal(fixed(-3.1, 2), '-3.10');
  assert.equal(fixed(-14.5, 0), '-14');
  assert.equal(fixed(0.5, 0), '0');
  assert.equal(fixed(1.5, 0), '2');
  assert.equal(fixed(1234.5678, 2), '1234.57');
});

test('net pay on each basis, travel included', () => {
  const r = route({ miles: 30, travelMiles: 10, travelDuration: 30 * MIN });
  const gas = (40 / 41) * 4.0896;
  assert.ok(Math.abs(cost({ ...s, basis: Basis.Gas }, 40) - gas) < 1e-9);
  assert.ok(Math.abs(cost({ ...s, basis: Basis.Estimate }, 40) - (gas + 40 * 0.18)) < 1e-9);
  assert.ok(Math.abs(cost({ ...s, basis: Basis.IRS }, 40) - 30.4) < 1e-9);
  assert.ok(Math.abs(net({ ...s, basis: Basis.IRS }, r) - (45 - 30.4)) < 1e-9);
  assert.ok(Math.abs(netPerHour({ ...s, basis: Basis.IRS }, r) - (45 - 30.4) / 2) < 1e-9);
  assert.equal(nextBasis(Basis.Estimate), Basis.IRS);
  assert.equal(nextBasis(Basis.IRS), Basis.Gas);
  assert.equal(nextBasis(Basis.Gas), Basis.Estimate);
});

test('travel eats the share of the hourly pay', () => {
  assert.ok(Math.abs(travelKept(route({ duration: 60 * MIN, travelDuration: 40 * MIN })) - 0.6) < 1e-12);
  assert.equal(travelKept(route()), 1);
});

test('the stale-costs warning appears after three months', () => {
  assert.equal(staleWarning(s, Date.UTC(2027, 0, 15)), '');
  assert.match(staleWarning(s, Date.UTC(2027, 1, 1)), /Costs last updated 2026-10-31, over 3 months ago/);
  assert.match(staleWarning({ ...s, updatedAt: 0 }, 0), /no update date/);
});

test('the line beside each cost says where it came from', () => {
  const typed = { mpg: '41', gasPerGal: '4.0896', irsPerMile: '0.76', wearPerMile: '0.18' };
  const now = zoned(2026, 11, 3, 9, 0, 0, TZ);
  const n = costNotes(s, typed, now);
  assert.equal(n.mpg.text, 'User 26-10-31, EPA 41 26-11-01, Δ 0 (0%)');
  assert.equal(n.gasPerGal.text, 'AAA $4.09 26-10-31, Δ 0 (0%)');
  assert.equal(n.irsPerMile.differs, false);
  const changed = costNotes(s, { ...typed, mpg: '45' }, now);
  assert.equal(changed.mpg.text, 'User 26-11-03, EPA 41 26-11-01, Δ +4 (+9.8%)');
  assert.equal(changed.mpg.differs, true);
});

test('hand-set costs are dated, and changing back clears the date', () => {
  const next = { ...s, mpg: 45 };
  markSetByHand(s, next, 123);
  assert.equal(next.mpgSetAt, 123);
  const back = { ...next, mpg: 41 };
  markSetByHand(next, back, 456);
  assert.equal(back.mpgSetAt, 0);
});

test('settings are validated', () => {
  validateSettings(s);
  assert.throws(() => validateSettings({ ...s, mpg: 0 }), /mpg/);
  assert.throws(() => validateSettings({ ...s, timezone: 'Mars/Base' }), /timezone/);
  assert.throws(() => validateSettings({ ...s, homeState: 'Maryland' }), /home state/);
  assert.throws(() => validateSettings({ ...s, homeZip: '123' }), /ZIP/);
});

test('a route closes at the end of the day it was posted, unless reopened', () => {
  const posted = zoned(2026, 11, 2, 14, 10, 0, TZ);
  const r = route({ postedAt: posted });
  assert.equal(autoClose(r, zoned(2026, 11, 2, 23, 59, 59, TZ), TZ), false);
  assert.equal(autoClose(r, zoned(2026, 11, 3, 0, 0, 1, TZ), TZ), true);
  assert.equal(r.closedAt, zoned(2026, 11, 2, 23, 59, 59, TZ));
  assert.equal(autoClosed(r, TZ), true);
  const re = route({ postedAt: posted, reopened: true });
  assert.equal(autoClose(re, zoned(2026, 11, 9, 0, 0, 0, TZ), TZ), false);
  assert.equal(autoClose(route(), Date.now(), TZ), false); // no posted time, no day to end
});

test('entry numbers are not reused and old sets are numbered in stored order', () => {
  const rs = [route({ entry: 3 }), route(), route({ entry: 1 })];
  assert.equal(nextEntry(rs), 4);
  assert.equal(numberEntries(rs), true);
  assert.deepEqual(rs.map((r) => r.entry), [3, 4, 1]);
});

const ctx = { settings: s, now: zoned(2026, 11, 2, 14, 10, 0, TZ) };

test('fields are replaced by what they were read as', () => {
  const n = (key, text, values) => normalizeField(key, text, { ...ctx, values }).value;
  assert.equal(n('duration', '5 39'), '5h:39m');
  assert.equal(n('pay', '$45.50'), '45.5');
  assert.equal(n('fit', 'e'), 'easy');
  assert.equal(n('postedAt', '3pm'), '2026-11-02 3:00pm EST');
  assert.equal(n('closedAt', '4pm', { postedAt: '2026-11-01 9:00am EST' }), '2026-11-01 4:00pm EST');
  assert.equal(n('origin', 'Bowie'), 'Bowie, MD');
  assert.equal(n('multiPickup', 'yes'), 'y');
  assert.equal(n('pay', '  '), '  ');
});

test('a field that does not read is left as typed, with the reason', () => {
  const r = normalizeField('duration', 'soon', ctx);
  assert.equal(r.value, 'soon');
  assert.match(r.error, /duration must look like/);
  assert.match(normalizeField('deliveries', '0', ctx).error, /deliveries must be a whole number, 1 or more/);
  assert.match(normalizeField('postedAt', 'later', ctx).error, /^posted: /);
});

test('a route is built from the form and shown again for editing', () => {
  const r = routeFromForm({ pay: '45.5', miles: '12', duration: '1:30', deliveries: '3', fit: 'tight', origin: 'Bowie', vendor: 'CVS', heaviestLb: '30', closedAt: '' }, ctx);
  assert.deepEqual(r, {
    pay: 45.5, miles: 12, duration: 90 * MIN, deliveries: 3, fit: Fit.Tight, vendor: 'CVS', origin: 'Bowie, MD',
    heaviestLb: 30, postedAt: ctx.now,
  });
  const form = formFromRoute(r, ctx);
  assert.equal(form.duration, '1h:30m');
  assert.equal(form.postedAt, '2026-11-02 2:10pm EST');
  assert.deepEqual(routeFromForm(form, ctx), r);
  assert.throws(() => routeFromForm({ pay: '', miles: '1', duration: '1h', deliveries: '1' }, ctx), /pay is required/);
  assert.throws(() => routeFromForm({ pay: '1', miles: '0', duration: '1h', deliveries: '1' }, ctx), /miles must be more than zero/);
  assert.throws(() => routeFromForm({ pay: '1', miles: '1', duration: '1h', deliveries: '1', postedAt: '3pm', closedAt: '1pm' }, ctx), /before the route was posted/);
});

test('ranking: closed sink, no-fit sinks below them, close values favour the shorter route', () => {
  const posted = zoned(2026, 11, 2, 14, 10, 0, TZ);
  const routes = [
    route({ pay: 100, miles: 5, duration: 60 * MIN, closedAt: posted + 1 }), // closed
    route({ pay: 90, miles: 5, duration: 60 * MIN, fit: Fit.No }), // does not fit
    route({ pay: 50, miles: 5, duration: 60 * MIN }),
    route({ pay: 50.1, miles: 5, duration: 90 * MIN }), // within $0.25/hr of the one above but longer
  ];
  const noMiles = { ...s, wearPerMile: 0, irsPerMile: 0, gasPerGal: 0 };
  assert.deepEqual(ranked(routes, Sort.Pay, noFilter(), noMiles), [2, 3, 0, 1]);
  assert.deepEqual([...topBy(routes, Sort.Pay, noFilter(), noMiles)], [[2, 1], [3, 2]]);
  assert.deepEqual(ranked(routes, Sort.Pay, { maxDuration: 75 * MIN, duplicatesOnly: false }, noMiles), [2, 0, 1]);
});

test('suggestions are the most used first, one spelling per value', () => {
  assert.deepEqual(rankValues(['Walmart', 'cvs', 'Walmart', 'CVS', 'CVS', '', 'Aldi', 'walmart']), ['CVS', 'Walmart', 'Aldi']);
  assert.equal(suggestion('wal', ['CVS', 'Walmart']), 'Walmart');
  assert.equal(suggestion('walmart', ['Walmart']), '');
  assert.equal(suggestion('', ['Walmart']), '');
  assert.deepEqual(mergeDistinct(['A', 'b'], ['B', ' c ', '']), ['A', 'b', 'c']);
  assert.equal(latestCarrier([{ carrier: 'Roadie', postedAt: 5 }, { carrier: 'DoorDash', postedAt: 9 }, { postedAt: 20 }]), 'DoorDash');
});

test('the breakdown has the working for the chosen basis', () => {
  const r = route({ miles: 30, travelMiles: 10, travelDuration: 30 * MIN, postedAt: zoned(2026, 11, 2, 14, 10, 0, TZ) });
  const b = breakdown(r, s);
  assert.match(b.headline, /^From \$30\.00\/hr paid to \$.*\/hr net {2}· {2}posted/);
  assert.deepEqual(b.rows.map((x) => x.label), ['Pay', 'Driven', 'Duration', 'Gas', 'Wear', 'Net pay', 'Net/hr']);
  assert.equal(b.rows[1].working, '30.0 mi route + 10.0 mi travel = 40.0 mi');
  assert.equal(breakdown(r, { ...s, basis: Basis.IRS }).rows[3].label, 'IRS rate');
});
