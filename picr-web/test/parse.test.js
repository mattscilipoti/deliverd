// Ported from picr's route_test.go (parsing) and closed_test.go (times).
import test from 'node:test';
import assert from 'node:assert/strict';
import { MIN, HOUR, parseDuration, formatDuration, parseMoney, parseNumber, parseFit, parseBool, Fit, money, smallMoney } from '../js/core/parse.js';
import { parseWhen, formatWhen, whenInput, postedText } from '../js/core/when.js';
import { zoned, endOfDay } from '../js/core/zone.js';

const TZ = 'America/New_York';

test('parseDuration reads the forms the form accepts', () => {
  const want = {
    '1h:30m': 90 * MIN, '1h30m': 90 * MIN, '1H 30M': 90 * MIN, '1:30': 90 * MIN, '2h': 2 * HOUR, '45m': 45 * MIN,
    45: 45 * MIN, '0h:45m': 45 * MIN, '5 39': 339 * MIN, '5 39m': 339 * MIN, '5h 39': 339 * MIN, '  2   05 ': 125 * MIN,
  };
  for (const [input, ms] of Object.entries(want)) assert.equal(parseDuration(input), ms, input);
  for (const bad of ['', 'abc', '0', '0h:0m', 'h', '1h:xm', '-5m', '1:', '1 2 3', 'a 5', '0 0']) {
    assert.throws(() => parseDuration(bad), undefined, JSON.stringify(bad));
  }
});

test('formatDuration round-trips', () => {
  for (const d of [45 * MIN, HOUR, 95 * MIN]) assert.equal(parseDuration(formatDuration(d)), d);
  assert.equal(formatDuration(339 * MIN), '5h:39m');
  assert.equal(formatDuration(45 * MIN), '45m');
});

test('parseMoney and parseNumber', () => {
  assert.equal(parseMoney('$45.50'), 45.5);
  assert.equal(parseMoney('1,200'), 1200);
  for (const bad of ['', 'abc', '-1', '1e', '0x10', 'Infinity']) assert.throws(() => parseMoney(bad), undefined, bad);
  assert.equal(parseNumber(' 12.5 ', 'miles'), 12.5);
  assert.throws(() => parseNumber('x', 'miles'), /miles must be a number/);
});

test('parseFit and parseBool', () => {
  assert.equal(parseFit('E'), Fit.Easy);
  assert.equal(parseFit('tight'), Fit.Tight);
  assert.equal(parseFit('n'), Fit.No);
  assert.equal(parseFit(''), Fit.Unknown);
  assert.throws(() => parseFit('maybe'));
  assert.equal(parseBool('y', 'x'), true);
  assert.equal(parseBool('', 'x'), false);
  assert.throws(() => parseBool('q', 'multi-pickup'), /multi-pickup must be y or n/);
});

test('money formats losses with a leading minus', () => {
  assert.equal(money(45), '$45.00');
  assert.equal(money(-3.1), '-$3.10');
  assert.equal(smallMoney(-0.2), '$0');
  assert.equal(smallMoney(-3.6), '-$4');
});

const posted = zoned(2026, 11, 2, 14, 10, 0, TZ); // 2026-11-02 2:10pm EST
const at = (y, mo, d, h, mi) => zoned(y, mo, d, h, mi, 0, TZ);

test('parseWhen takes a clock time on the route\'s date or a date and time', () => {
  const want = {
    '3:45pm': at(2026, 11, 2, 15, 45), '3:45 PM': at(2026, 11, 2, 15, 45), '15:45': at(2026, 11, 2, 15, 45),
    '4pm': at(2026, 11, 2, 16, 0), '2026-11-03 9:05am': at(2026, 11, 3, 9, 5), '11/3 9:05am': at(2026, 11, 3, 9, 5),
    '11/3 21:05': at(2026, 11, 3, 21, 5), '2026-11-02 2:10pm EST': posted, '12am': at(2026, 11, 2, 0, 0), '12pm': at(2026, 11, 2, 12, 0),
  };
  for (const [input, ms] of Object.entries(want)) assert.equal(parseWhen(input, posted, TZ), ms, input);
  for (const bad of ['', 'soon', '25:99', '3:45pm tomorrow', '11/40 3pm', '2/30 3pm']) {
    assert.throws(() => parseWhen(bad, posted, TZ), undefined, JSON.stringify(bad));
  }
});

test('times are shown in the zone setting, with its abbreviation', () => {
  assert.equal(whenInput(posted, TZ), '2026-11-02 2:10pm EST');
  assert.equal(whenInput(posted, 'America/Chicago'), '2026-11-02 1:10pm CST');
  assert.equal(whenInput(at(2026, 7, 4, 9, 0), TZ), '2026-07-04 9:00am EDT');
  assert.equal(postedText(posted, TZ), '11/2 2:10p');
  assert.equal(postedText(at(2026, 11, 2, 0, 5), TZ), '11/2 12:05a');
  assert.equal(whenInput(0, TZ), '');
});

test('formatWhen leaves out the date on the same day', () => {
  assert.equal(formatWhen(at(2026, 11, 2, 15, 45), posted, TZ), '3:45pm');
  assert.equal(formatWhen(at(2026, 11, 3, 9, 5), posted, TZ), 'Nov 3 9:05am');
  assert.equal(formatWhen(at(2027, 1, 3, 9, 5), posted, TZ), '2027-01-03 9:05am');
  assert.equal(formatWhen(at(2026, 11, 3, 9, 5), 0, TZ), 'Nov 3 9:05am');
});

test('a day ends at 23:59:59 in the zone, across the clocks changing', () => {
  assert.equal(endOfDay(posted, TZ), zoned(2026, 11, 2, 23, 59, 59, TZ));
  // 2026-11-01 is the day the clocks go back: that day is 25 hours long.
  const sunday = zoned(2026, 11, 1, 12, 0, 0, TZ);
  assert.equal(whenInput(endOfDay(sunday, TZ), TZ), '2026-11-01 11:59pm EST');
});

test('unsure is typed as u or unsure, and picr saves a fit as its word but still reads the number', async () => {
  const { routeFromPicr, routeToPicr } = await import('../js/core/picrjson.js');
  for (const s of ['u', 'Unsure', '?', 'n/a']) assert.equal(parseFit(s), Fit.Unsure);
  const base = { pay: 10, miles: 5, duration: 600e9, deliveries: 1 };
  assert.equal(routeFromPicr({ ...base, fit: 'tight' }).fit, Fit.Tight);
  assert.equal(routeFromPicr({ ...base, fit: 2 }).fit, Fit.Tight);
  assert.equal(routeFromPicr({ ...base, fit: 'unsure' }).fit, Fit.Unsure);
  assert.equal(routeToPicr({ ...routeFromPicr({ ...base, fit: 4 }) }).fit, 'unsure');
});
