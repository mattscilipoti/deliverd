// Suggestions for the Carrier, Vendor, Origin, Destination and Fit fields: the values in every
// saved set, most used first, offered as grayed text after what you have typed. Tab (or a tap)
// takes the suggestion. Ported from picr's suggest.go.

// rankValues is the distinct non-blank values in all, most frequent first (ties alphabetical).
// Two spellings that differ only in case are one value, shown as most often typed.
export function rankValues(all) {
  const byKey = new Map();
  for (let v of all) {
    v = (v ?? '').trim();
    if (!v) continue;
    const key = v.toLowerCase();
    let t = byKey.get(key);
    if (!t) {
      t = { count: 0, spell: new Map(), display: '' };
      byKey.set(key, t);
    }
    t.count++;
    t.spell.set(v, (t.spell.get(v) ?? 0) + 1);
    if (!t.display || t.spell.get(v) > t.spell.get(t.display)) t.display = v;
  }
  return [...byKey.entries()]
    .sort((a, b) => b[1].count - a[1].count || (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0))
    .map(([, t]) => t.display);
}

export const vendorsOf = (routes) => rankValues(routes.map((r) => r.vendor));
export const carriersOf = (routes) => rankValues(routes.map((r) => r.carrier));
export const placesOf = (routes) => rankValues(routes.flatMap((r) => [r.origin, r.destination]));

// latestCarrier is the carrier of the most recently posted route that has one ("" if none).
export function latestCarrier(routes) {
  let best = null;
  for (const r of routes) {
    if (r.carrier && (!best || (r.postedAt ?? 0) > (best.postedAt ?? 0))) best = r;
  }
  return best ? best.carrier : '';
}

// mergeDistinct is a followed by the values in b that a doesn't have (ignoring case and blanks).
export function mergeDistinct(a, b) {
  const seen = new Set();
  const out = [];
  for (let v of [...a, ...b]) {
    v = (v ?? '').trim();
    if (v && !seen.has(v.toLowerCase())) {
      seen.add(v.toLowerCase());
      out.push(v);
    }
  }
  return out;
}

// suggestion is the first value that continues what was typed (ignoring case), or "".
export function suggestion(typed, values) {
  if (typed === '') return '';
  const t = typed.toLowerCase();
  return values.find((v) => v.length > typed.length && v.toLowerCase().startsWith(t)) ?? '';
}
