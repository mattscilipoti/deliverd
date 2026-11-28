// Reading and writing picr's saved-set files, so a set moves between picr and picr-web. A set is
// {"name", "routes"}; picr saves durations as nanoseconds and times as RFC 3339, and older sets
// call things "start", "end", "created", "goneAt", "time" and "travelTime" (picr's
// Route.UnmarshalJSON). Here durations are milliseconds and times epoch milliseconds.

import { fitString, parseFit } from './parse.js';
import { validate } from './route.js';

const NS = 1e6; // nanoseconds per millisecond

const ms = (ns) => Math.round((ns ?? 0) / NS);
function when(t) {
  if (!t || t.startsWith('0001-')) return 0; // Go's zero time
  const v = Date.parse(t);
  return Number.isNaN(v) ? 0 : v;
}

// routeFromPicr converts one route as picr saves it.
export function routeFromPicr(o) {
  const r = {
    pay: o.pay,
    miles: o.miles,
    duration: ms(o.duration || o.time),
    deliveries: o.deliveries,
  };
  if (o.fit) r.fit = typeof o.fit === 'string' ? parseFit(o.fit) : o.fit; // picr saves the word; older sets hold the number
  if (o.multiPickup) r.multiPickup = true;
  const origin = o.origin || o.start;
  const destination = o.destination || o.end;
  if (origin) r.origin = origin;
  if (destination) r.destination = destination;
  for (const k of ['entry', 'carrier', 'vendor', 'items', 'heaviestLb', 'totalLb', 'maxDimIn', 'travelMiles',
    'travelFrom', 'travelTo', 'travelAddress', 'vendorPick']) {
    if (o[k]) r[k] = o[k];
  }
  const td = ms(o.travelDuration || o.travelTime);
  if (td) r.travelDuration = td;
  const posted = when(o.postedAt || o.created);
  if (posted) r.postedAt = posted;
  const closed = when(o.closedAt || o.goneAt);
  if (closed) r.closedAt = closed;
  if (o.reopened) r.reopened = true;
  validate(r);
  return r;
}

// parseSet reads the text of a picr set file: {name, routes}. It throws why it can't.
export function parseSet(text, fallbackName = '') {
  let o;
  try {
    o = JSON.parse(text);
  } catch (e) {
    throw new Error(`not valid JSON: ${e.message}`);
  }
  if (!o || !Array.isArray(o.routes)) throw new Error('not a saved set: no "routes" list');
  const routes = o.routes.map((x, i) => {
    try {
      return routeFromPicr(x);
    } catch (e) {
      throw new Error(`route #${i + 1} has an invalid ${e.message.replace(/^invalid /, '')}`);
    }
  });
  return { name: o.name || fallbackName, routes };
}

const iso = (t) => new Date(t).toISOString();

// routeToPicr converts one route to picr's saved form, with picr's key order and omitting what
// picr omits.
export function routeToPicr(r) {
  const o = {
    pay: r.pay,
    miles: r.miles,
    duration: r.duration * NS,
    deliveries: r.deliveries,
  };
  if (r.fit) o.fit = fitString(r.fit); // the word, as picr saves it
  if (r.multiPickup) o.multiPickup = true;
  if (r.origin) o.origin = r.origin;
  if (r.destination) o.destination = r.destination;
  if (r.entry) o.entry = r.entry;
  if (r.carrier) o.carrier = r.carrier;
  if (r.vendor) o.vendor = r.vendor;
  for (const k of ['items', 'heaviestLb', 'totalLb', 'maxDimIn', 'travelMiles']) if (r[k]) o[k] = r[k];
  if (r.travelDuration) o.travelDuration = r.travelDuration * NS;
  for (const k of ['travelFrom', 'travelTo', 'travelAddress', 'vendorPick']) if (r[k]) o[k] = r[k];
  if (r.postedAt) o.postedAt = iso(r.postedAt);
  if (r.closedAt) o.closedAt = iso(r.closedAt);
  if (r.reopened) o.reopened = true;
  return o;
}

// serializeSet writes a set as picr's file text.
export function serializeSet(name, routes) {
  return `${JSON.stringify({ name, routes: routes.map(routeToPicr) }, null, 2)}\n`;
}
