// The route record and what is computed from it: $/hr, $/mile, travel totals, closing at the end
// of the day, entry numbers. Ported from picr's route.go, closed.go and entry.go.
//
// A route is a plain object with picr's saved field names, except that durations are
// milliseconds (duration, travelDuration) and times are milliseconds since the epoch
// (postedAt, closedAt), 0 for none. fit is a Fit.

import { cfg } from './config.js';
import { HOUR } from './parse.js';
import { endOfDay } from './zone.js';

export const TRAVEL_TO_CITY = 'city';
export const TRAVEL_TO_VENDOR = 'vendor';
export const CITY_MARK = '🚕';
export const VENDOR_MARK = '🛍️';

export const isClosed = (r) => !!r.closedAt;
export const many = (r) => r.deliveries > cfg.manyDeliveries;
export const heavy = (r) => (r.heaviestLb ?? 0) >= cfg.heavyLb;
export const veryHeavy = (r) => (r.heaviestLb ?? 0) > cfg.redHeavyLb;

export const totalMiles = (r) => r.miles + (r.travelMiles ?? 0);
export const totalDuration = (r) => r.duration + (r.travelDuration ?? 0);
export const hours = (ms) => ms / HOUR;

export const perHour = (r) => r.pay / hours(r.duration);
export const perMile = (r) => r.pay / r.miles;
export const perDelivery = (r) => r.pay / r.deliveries;

// itemCount is how many items there are: the count given, or else the deliveries, which are at
// least one item each.
export const itemCount = (r) => (r.items > 0 ? r.items : r.deliveries);

// travelKept is the share, from 0 to 1, of the route's pay per hour or per mile that is left once
// the travel is counted, whichever of the two is lower: a 60-minute route with 40 minutes of
// travel keeps 60/100 = 60% of its hourly pay. 1 means no travel.
export function travelKept(r) {
  let kept = 1;
  if (r.travelDuration > 0) kept = Math.min(kept, r.duration / totalDuration(r));
  if (r.travelMiles > 0) kept = Math.min(kept, r.miles / totalMiles(r));
  return kept;
}

// autoClosed reports that the route was closed by the end of its day, not by you.
export function autoClosed(r, tz) {
  return isClosed(r) && !!r.postedAt && r.closedAt === endOfDay(r.postedAt, tz);
}

// autoClose closes the route at the end of the day it was posted, if that day is over, it is
// still open, and it has not been reopened; it says whether it did. A route with no postedAt has
// no day to end.
export function autoClose(r, now, tz) {
  if (!r.postedAt || isClosed(r) || r.reopened) return false;
  const end = endOfDay(r.postedAt, tz);
  if (now <= end) return false;
  r.closedAt = end;
  return true;
}

// missing lists the required fields the route has no value for. Pay, miles, time and deliveries
// cannot be missing (a set that lacks them does not load), so today that is only the posted time.
export function missing(r) {
  return cfg.requirePosted && !r.postedAt ? ['Posted'] : [];
}

// travelMark is the icon for what the looked-up travel was measured to, or "" for typed numbers.
export function travelMark(r) {
  if (r.travelTo === TRAVEL_TO_VENDOR) return VENDOR_MARK;
  if (r.travelTo === TRAVEL_TO_CITY || r.travelFrom) return CITY_MARK; // looked up before the vendor could be: the city
  return '';
}

// nextEntry is the number for a route entered now: one past the highest in the set.
export function nextEntry(routes) {
  return routes.reduce((n, r) => Math.max(n, r.entry ?? 0), 0) + 1;
}

// numberEntries gives a route saved before entry numbers were kept the next number, in the order
// the routes are stored. It reports whether it changed any.
export function numberEntries(routes) {
  let changed = false;
  for (const r of routes) {
    if (!r.entry) {
      r.entry = nextEntry(routes);
      changed = true;
    }
  }
  return changed;
}

// validate throws why a route can't be kept, as picr's Store.Load does when it opens a set.
export function validate(r) {
  const num = (v) => v === undefined || (Number.isFinite(v) && v >= 0);
  const ok = Number.isFinite(r.pay) && r.pay >= 0 && Number.isFinite(r.miles) && r.miles > 0 &&
    r.duration > 0 && r.deliveries >= 1 && num(r.heaviestLb) && num(r.totalLb) && num(r.maxDimIn) &&
    num(r.travelMiles) && num(r.items) && num(r.travelDuration);
  if (!ok) throw new Error('invalid pay, miles, time, deliveries, weight, size or travel');
}
