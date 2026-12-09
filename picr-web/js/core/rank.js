// Ranking and filtering routes by a sort key: closed routes sink, ones that do not fit sink below
// them, close values are broken by the shorter route, and the top three of each column are
// marked. Ported from picr's route.go.

import { cfg } from './config.js';
import { Fit, formatDuration } from './parse.js';
import { Sort, sortIsMoney, sortValue } from './columns.js';
import { duplicateRoutes } from './dups.js';
import { isClosed } from './route.js';

export const DEFAULT_SORT = Sort.NetPerHour;

// A filter hides routes from the list. The empty one shows everything. maxDuration is in
// milliseconds, 0 for off; postedFrom and postedTo bound when a route was posted (ms, 0 for no
// limit on that side), and postedText says what they are (see range.js).
export const noFilter = () => ({ maxDuration: 0, duplicatesOnly: false, postedFrom: 0, postedTo: 0, postedText: '' });
const postedLimited = (f) => !!(f.postedFrom || f.postedTo);
export const filterActive = (f) => f.maxDuration > 0 || f.duplicatesOnly || postedLimited(f);

// filterMatch applies the filters that look at one route alone; duplicatesOnly needs the other
// routes too, so ranked applies it. A route with no posted time is outside any posted limit.
export function filterMatch(f, r) {
  if (postedLimited(f) && (!r.postedAt || r.postedAt < f.postedFrom || (f.postedTo && r.postedAt > f.postedTo))) return false;
  return f.maxDuration <= 0 || r.duration < f.maxDuration;
}

export function filterText(f) {
  const parts = [];
  if (postedLimited(f) && f.postedText) parts.push(f.postedText);
  if (f.maxDuration > 0) parts.push(`duration under ${formatDuration(f.maxDuration)}`);
  if (f.duplicatesOnly) parts.push('possible duplicates only');
  return parts.length ? parts.join(', ') : 'none';
}

// rankTier is which group a route is ranked in: the open ones first, then the closed, then the
// ones that do not fit (closed or not), which are never worth taking.
export function rankTier(r) {
  if (r.fit === Fit.No) return 2;
  return isClosed(r) ? 1 : 0;
}

// ranked returns indexes into routes that pass f, best first by k. Routes whose values are within
// the tie tolerance are ordered shortest time first, and routes that don't fit come last. Ties
// keep entry order.
export function ranked(routes, k, f, s) {
  let idx = [];
  routes.forEach((r, i) => {
    if (filterMatch(f, r)) idx.push(i);
  });
  if (f.duplicatesOnly) {
    const dups = duplicateRoutes(routes, idx);
    idx = idx.filter((i) => dups.has(i));
  }
  const money = sortIsMoney(k);
  const better = (a, b) => {
    const va = sortValue(k, a, s);
    const vb = sortValue(k, b, s);
    if (!money) return va > vb;
    if (Math.abs(va - vb) > cfg.tieTolerance) return va > vb;
    return a.duration < b.duration;
  };
  // Insertion sort keeps equal routes in the order they were entered.
  for (let i = 1; i < idx.length; i++) {
    for (let j = i; j > 0 && better(routes[idx[j]], routes[idx[j - 1]]); j--) {
      [idx[j], idx[j - 1]] = [idx[j - 1], idx[j]];
    }
  }
  // Closed routes sink to the bottom, and below them the ones that do not fit; each group keeps its order.
  return idx
    .map((v, p) => [v, p])
    .sort((a, b) => rankTier(routes[a[0]]) - rankTier(routes[b[0]]) || a[1] - b[1])
    .map((x) => x[0]);
}

// topBy maps the routes (indexes into routes) that pass f and rank in the first topRoutesMarked
// when ranked by k to that rank, starting at 1. Routes that don't fit the vehicle are never among them.
export function topBy(routes, k, f, s) {
  const top = new Map();
  for (const i of ranked(routes, k, f, s)) {
    if (top.size >= Math.min(cfg.topRoutesMarked, 9)) break;
    if (k === Sort.Posted && !routes[i].postedAt) continue; // no time, no rank
    if (routes[i].fit !== Fit.No && !isClosed(routes[i])) top.set(i, top.size + 1);
  }
  return top;
}

// tiebreakAffected reports which routes in order (indexes into routes) were ranked differently
// because of the tie rule: those in a pair that sits in the opposite order to what plain value
// ranking would give.
export function tiebreakAffected(routes, order, k, s) {
  const out = new Set();
  if (!sortIsMoney(k)) return out;
  order.forEach((i, p) => {
    for (const j of order.slice(p + 1)) {
      const a = routes[i];
      const b = routes[j];
      if (rankTier(a) !== rankTier(b)) continue;
      const va = sortValue(k, a, s);
      const vb = sortValue(k, b, s);
      // i is ahead of j; plain ranking would put j first if it is worth more, or, when equal, if it was entered earlier.
      if (vb > va || (vb === va && j < i)) {
        out.add(i);
        out.add(j);
      }
    }
  });
  return out;
}
