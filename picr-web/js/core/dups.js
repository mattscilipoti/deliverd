// Possible duplicates: pairs of routes where most of pay, miles, time and deliveries match.
// Ported from picr's warnings.go. It stands apart from alerts.js because ranking uses it too.

import { cfg } from './config.js';
import { fixed, formatDuration, money } from './parse.js';

// duplicateFields compares two routes and returns which of pay, miles, time and deliveries match
// and which differ (with both values).
export function duplicateFields(a, b) {
  const matched = [];
  const differ = [];
  const add = (ok, name, av, bv) => (ok ? matched.push(name) : differ.push(`${name} ${av} vs ${bv}`));
  add(Math.abs(a.pay - b.pay) <= cfg.duplicatePayTolerance, 'pay', money(a.pay), money(b.pay));
  add(Math.abs(a.miles - b.miles) <= 0.05, 'miles', fixed(a.miles, 1), fixed(b.miles, 1));
  add(Math.abs(a.duration - b.duration) <= cfg.duplicateTimeToleranceMs, 'duration', formatDuration(a.duration), formatDuration(b.duration));
  add(a.deliveries === b.deliveries, 'deliveries', String(a.deliveries), String(b.deliveries));
  return { matched, differ };
}

// duplicateRoutes is the set of routes (indexes into routes), among those in idx, that may be a
// duplicate of another one of them.
export function duplicateRoutes(routes, idx) {
  const out = new Set();
  for (let p = 0; p < idx.length; p++) {
    for (let q = p + 1; q < idx.length; q++) {
      if (duplicateFields(routes[idx[p]], routes[idx[q]]).matched.length >= cfg.duplicateMatches) {
        out.add(idx[p]);
        out.add(idx[q]);
      }
    }
  }
  return out;
}
