// Short labels for a route's origin and destination (initials, home state left out) and how the
// Route column fits them into a width. Ported from picr's route_label.go. Widths are in cells; a
// character counts as one except wide (CJK, emoji) ones, which count two.

import { cfg } from './config.js';
import { splitState } from './states.js';

// Route column layouts. The origin is the less important of the two, so it is dim and short; the
// destination gets the room first.
export const ROUTE_MODES = [
  { name: 'initials', width: 24 }, // "S,VA→FortGeorgeG.Meade"
  { name: 'no spaces', width: 32 }, // "Sterling,VA→FortGeorgeG.Meade"
];

export function cellWidth(s) {
  let n = 0;
  for (const ch of s) {
    const c = ch.codePointAt(0);
    if (c >= 0x300 && c <= 0x36f) continue; // combining
    n += (c >= 0x1100 && c <= 0x115f) || (c >= 0x2e80 && c <= 0xa4cf) || (c >= 0xac00 && c <= 0xd7a3) ||
      (c >= 0xf900 && c <= 0xfaff) || (c >= 0xfe30 && c <= 0xfe6f) || (c >= 0xff00 && c <= 0xff60) ||
      (c >= 0x1f300 && c <= 0x1faff) ? 2 : 1;
  }
  return n;
}

// truncate is s cut to w cells, with tail (an ellipsis, or nothing) taking the last place.
function truncate(s, w, tail) {
  if (cellWidth(s) <= w) return s;
  const room = w - cellWidth(tail);
  let out = '';
  for (const ch of s) {
    if (cellWidth(out + ch) > room) break;
    out += ch;
  }
  return out + tail;
}

const clip = (s, w) => (w <= 0 ? '' : truncate(s, w, '…'));
const abbrev = (s, w) => (w <= 0 ? '' : truncate(s, w, ''));

// originLabel is an origin's initials, then its state if that isn't home, then an arrow, with no
// spaces: "Glen Burnie, MD" is "GB→" at home in MD, and "Sterling, VA" is "S,VA→".
export function originLabel(start, home) {
  const [place, state] = splitState(start);
  let initials = '';
  for (const w of place.split(/[\s\-,]+/)) {
    const m = /[\p{L}\p{N}]/u.exec(w);
    if (m) initials += m[0].toUpperCase();
  }
  if (!initials) initials = '?';
  const suffix = state && state.toLowerCase() !== home.toLowerCase() ? `,${state}` : '';
  return abbrev(initials, cfg.maxOriginCells - cellWidth(suffix) - 1) + suffix + '→';
}

// compact is a place without spaces and with its state as ",ST" unless that is the home state:
// "Fort George G Meade, Maryland" is "FortGeorgeGMeade" at home in MD and "FortGeorgeGMeade,MD"
// anywhere else.
export function compact(s, home) {
  const [place, state] = splitState(s);
  let out = place.split(/\s+/).join('');
  if (state && state.toLowerCase() !== home.toLowerCase()) out += `,${state}`;
  return out;
}

// compactClipped is compact(s, home) fitted into w cells. When the place has to be cut and
// carries a state, the city is cut and the ellipsis stands where the comma was, so the state
// survives: "DullesInternatio…VA". With no state to keep, the ellipsis just ends the name.
export function compactClipped(s, home, w) {
  const full = compact(s, home);
  if (cellWidth(full) <= w) return full;
  const i = full.indexOf(',');
  if (i < 0) return clip(full, w);
  const tail = `…${full.slice(i + 1)}`;
  const room = w - cellWidth(tail);
  if (room < 1) return clip(full, w);
  return abbrev(full.slice(0, i), room) + tail;
}

const segmentsWidth = (segs) => segs.reduce((n, s) => n + cellWidth(s.text), 0);

// withVendor adds the vendor after the destination, set off by a dot and dim, cut to the room left
// in w cells (and to maxVendorCells). With too little room, or no vendor, segs stay as they are.
function withVendor(segs, vendor, w) {
  const room = Math.min(w - segmentsWidth(segs), cfg.maxVendorCells + 1) - 1; // 1 for the dot
  if (!vendor || room < cfg.minVendorCells) return segs;
  return [...segs, { text: `·${clip(vendor, room)}`, dim: true }];
}

// routeSegments lays out route r (number n, for the fallback name) in at most mode.width cells.
// dup is its number among routes that share its text (1, 2, ...), shown as " #1" after the name,
// or 0 for none. Places lose their spaces and their home state; other states are two-letter
// codes. A vendor stands where a missing destination would.
export function routeSegments(r, n, mode, home, dup = 0) {
  let w = mode.width;
  const start = (r.origin ?? '').trim();
  const end = (r.destination ?? '').trim();
  const vendor = (r.vendor ?? '').trim();
  if (!start && !end && !vendor) return [{ text: `Route ${n}`, dim: false }];
  let suffix = '';
  if (dup > 0) {
    suffix = ` #${dup}`;
    w -= cellWidth(suffix);
  }
  let segs;
  if (!start && !end) {
    segs = [{ text: `→${clip(vendor, w - 1)}`, dim: false }];
  } else if (!start) {
    segs = withVendor([{ text: `→${compactClipped(end, home, w - 1)}`, dim: false }], vendor, w);
  } else {
    const label = mode.name === 'no spaces' ? `${compact(start, home)}→` : originLabel(start, home);
    if (end) {
      segs = withVendor([{ text: label, dim: true }, { text: compactClipped(end, home, w - cellWidth(label)), dim: false }], vendor, w);
    } else if (vendor) {
      segs = [{ text: label, dim: true }, { text: clip(vendor, w - cellWidth(label)), dim: false }];
    } else {
      segs = [{ text: clip(label, w), dim: true }];
    }
  }
  segs[segs.length - 1].text += suffix;
  return segs;
}

// duplicateNumbers numbers the routes whose route text is the same as another's: 1, 2, ... in the
// order they are in the set (so a number stays with its route as the ranking changes), 0 for a
// route whose text is its own.
export function duplicateNumbers(routes, mode, home) {
  const text = routes.map((r, i) => routeSegments(r, i + 1, mode, home, 0).map((s) => s.text).join(''));
  const total = new Map();
  for (const t of text) total.set(t, (total.get(t) ?? 0) + 1);
  const seen = new Map();
  return text.map((t) => {
    if (total.get(t) <= 1) return 0;
    seen.set(t, (seen.get(t) ?? 0) + 1);
    return seen.get(t);
  });
}
