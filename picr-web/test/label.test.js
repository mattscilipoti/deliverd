// Ported from picr's route_label tests and the README's examples.
import test from 'node:test';
import assert from 'node:assert/strict';
import { splitState, normalizeState, withHomeState, displayPlace } from '../js/core/states.js';
import { originLabel, compact, compactClipped, routeSegments, duplicateNumbers, ROUTE_MODES } from '../js/core/label.js';

const text = (segs) => segs.map((s) => s.text).join('');
const [INITIALS, SPACELESS] = ROUTE_MODES;

test('states are normalised and split', () => {
  assert.equal(normalizeState('D.C.'), 'DC');
  assert.equal(normalizeState('west virginia'), 'WV');
  assert.equal(normalizeState('xx'), null);
  for (const s of ['Sterling, VA', 'Sterling VA', 'Sterling, Virginia', 'Sterling Virginia']) {
    assert.deepEqual(splitState(s), ['Sterling', 'VA'], s);
  }
  assert.deepEqual(splitState('Virginia Beach'), ['Virginia Beach', '']);
  assert.deepEqual(splitState('stuff in'), ['stuff in', '']);
  assert.equal(displayPlace('Glen Burnie, Maryland'), 'Glen Burnie, MD');
});

test('the home state is added to a place with none', () => {
  assert.equal(withHomeState('Bowie', 'MD'), 'Bowie, MD');
  assert.equal(withHomeState('Sterling VA', 'MD'), 'Sterling, VA');
  assert.equal(withHomeState('Virginia', 'MD'), 'VA');
  assert.equal(withHomeState('', 'MD'), '');
  assert.equal(withHomeState('Bowie', ''), 'Bowie');
});

test('origin labels are initials, with a state only away from home', () => {
  assert.equal(originLabel('Glen Burnie, MD', 'MD'), 'GB→');
  assert.equal(originLabel('Sterling, VA', 'MD'), 'S,VA→');
  assert.equal(compact('Fort George G Meade, Maryland', 'MD'), 'FortGeorgeGMeade');
  assert.equal(compact('Fort George G Meade, Maryland', ''), 'FortGeorgeGMeade,MD');
});

test('a long destination is cut at the city and keeps its state', () => {
  const out = compactClipped('Dulles International Airport, VA', 'MD', 20);
  assert.match(out, /…VA$/);
  assert.ok(out.length <= 20);
  assert.match(compactClipped('Dulles International Airport', 'MD', 10), /…$/);
});

test('the Route column layouts', () => {
  const r = { origin: 'Sterling, VA', destination: 'Fort George G. Meade, MD' };
  assert.equal(text(routeSegments(r, 1, INITIALS, 'MD')), 'S,VA→FortGeorgeG.Meade');
  assert.equal(text(routeSegments(r, 1, SPACELESS, 'MD')), 'Sterling,VA→FortGeorgeG.Meade');
  assert.equal(text(routeSegments({}, 3, INITIALS, 'MD')), 'Route 3');
  assert.equal(text(routeSegments({ destination: 'Fort Meade, MD' }, 1, INITIALS, 'MD')), '→FortMeade');
  assert.equal(text(routeSegments({ origin: 'Glen Burnie, MD' }, 1, INITIALS, 'MD')), 'GB→');
});

test('the vendor stands where a destination is missing, and follows it otherwise', () => {
  assert.equal(text(routeSegments({ origin: 'Glen Burnie, MD', vendor: 'CVS' }, 1, INITIALS, 'MD')), 'GB→CVS');
  assert.equal(text(routeSegments({ vendor: 'Omaha Steaks' }, 1, INITIALS, 'MD')), '→Omaha Steaks');
  const segs = routeSegments({ origin: 'Glen Burnie, MD', destination: 'Bowie, MD', vendor: 'CVS' }, 1, INITIALS, 'MD');
  assert.equal(text(segs), 'GB→Bowie·CVS');
  assert.equal(segs[2].dim, true);
});

test('routes with the same text are numbered in set order', () => {
  const routes = [{ vendor: 'Walmart' }, { vendor: 'CVS' }, { vendor: 'Walmart' }, {}];
  assert.deepEqual(duplicateNumbers(routes, INITIALS, 'MD'), [1, 0, 2, 0]);
  assert.equal(text(routeSegments(routes[2], 3, INITIALS, 'MD', 2)), '→Walmart #2');
});
