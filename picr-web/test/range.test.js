import test from 'node:test';
import assert from 'node:assert/strict';
import { postedBounds, rangeError, todayRange, parseDate } from '../js/core/range.js';
import { filterActive, filterMatch, filterText, noFilter, ranked } from '../js/core/rank.js';
import { defaultSettings } from '../js/core/settings.js';
import { MIN } from '../js/core/parse.js';
import { zoned } from '../js/core/zone.js';

const TZ = 'America/New_York';
const at = (mo, d, h, mi, s = 0) => zoned(2026, mo, d, h, mi, s, TZ);
const route = (o = {}) => ({ pay: 45, miles: 20, duration: 90 * MIN, deliveries: 3, ...o });
const withRange = (range, now = at(11, 2, 14, 10)) => {
  const b = postedBounds(range, TZ, now);
  return { ...noFilter(), postedFrom: b.from, postedTo: b.to, postedText: b.text };
};

test('today is midnight to the last second, in the time zone setting', () => {
  const b = postedBounds(todayRange(), TZ, at(11, 2, 14, 10));
  assert.equal(b.from, at(11, 2, 0, 0));
  assert.equal(b.to, at(11, 2, 23, 59, 59) + 999);
  assert.equal(b.text, 'posted today');
  // 11:30pm Eastern on Nov 2 is already Nov 3 in UTC: today is still Nov 2
  assert.equal(postedBounds(todayRange(), TZ, at(11, 2, 23, 30)).from, at(11, 2, 0, 0));
  assert.notEqual(postedBounds(todayRange(), 'Asia/Tokyo', at(11, 2, 23, 30)).from, at(11, 2, 0, 0));
});

test('today limits the routes to ones posted today, and hides ones with no posted time', () => {
  const f = withRange(todayRange());
  assert.equal(filterMatch(f, route({ postedAt: at(11, 2, 0, 0) })), true);
  assert.equal(filterMatch(f, route({ postedAt: at(11, 2, 23, 59, 59) })), true);
  assert.equal(filterMatch(f, route({ postedAt: at(11, 1, 23, 59, 59) })), false);
  assert.equal(filterMatch(f, route({ postedAt: at(11, 3, 0, 0) })), false);
  assert.equal(filterMatch(f, route()), false);
  assert.equal(filterActive(f), true);
  assert.equal(filterText(f), 'posted today');
});

test('a date range includes both end dates; either end may be open', () => {
  const f = withRange({ mode: 'range', from: '2026-10-30', to: '2026-11-01' });
  assert.equal(filterMatch(f, route({ postedAt: at(10, 30, 0, 0) })), true);
  assert.equal(filterMatch(f, route({ postedAt: at(11, 1, 23, 0) })), true);
  assert.equal(filterMatch(f, route({ postedAt: at(11, 2, 0, 0) })), false);
  assert.equal(filterText(f), 'posted 2026-10-30 to 2026-11-01');
  const after = withRange({ mode: 'range', from: '2026-11-01', to: '' });
  assert.equal(filterMatch(after, route({ postedAt: at(12, 25, 9, 0) })), true);
  assert.equal(filterMatch(after, route({ postedAt: at(10, 31, 9, 0) })), false);
  const upTo = withRange({ mode: 'range', from: '', to: '2026-11-01' });
  assert.equal(filterMatch(upTo, route({ postedAt: at(1, 5, 9, 0) })), true);
  assert.equal(filterText(withRange({ mode: 'range', from: '2026-11-02', to: '2026-11-02' })), 'posted 2026-11-02');
});

test('all dates shows everything, including routes with no posted time', () => {
  const f = withRange({ mode: 'all', from: '', to: '' });
  assert.equal(filterMatch(f, route()), true);
  assert.equal(filterActive(f), false);
});

test('a blank range limits nothing; a bad one is explained', () => {
  assert.equal(filterActive(withRange({ mode: 'range', from: '', to: '' })), false);
  assert.match(rangeError({ mode: 'range', from: '2026-13-01', to: '' }), /isn't a date/);
  assert.match(rangeError({ mode: 'range', from: '2026-02-30', to: '' }), /isn't a date/);
  assert.match(rangeError({ mode: 'range', from: '2026-11-03', to: '2026-11-01' }), /after the last/);
  assert.equal(rangeError({ mode: 'range', from: '2026-11-01', to: '2026-11-03' }), '');
  assert.equal(rangeError(todayRange()), '');
  assert.deepEqual(parseDate('2026-11-02'), [2026, 11, 2]);
});

test('the range feeds ranking: only routes in it are listed', () => {
  const routes = [route({ postedAt: at(11, 1, 9, 0) }), route({ postedAt: at(11, 2, 9, 0), pay: 60 }), route()];
  assert.deepEqual(ranked(routes, 0, withRange(todayRange()), defaultSettings()), [1]);
  assert.deepEqual(ranked(routes, 0, withRange({ mode: 'all', from: '', to: '' }), defaultSettings()).length, 3);
});
