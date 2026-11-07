// Reading and showing moments: a clock time ("3:45pm", "15:45") or a date and a clock time
// ("2026-11-02 3:45pm", "11/2 15:45"), and the short forms the table and the working use.
// Ported from picr's when.go and columns.go. Every function takes the zone name.

import { abbrev, clock12, monthName, parts, ymd, zoned } from './zone.js';

// isZoneName is true for a zone abbreviation as shown after a time: EST, EDT, UTC.
function isZoneName(s) {
  return s.length >= 2 && s.length <= 5 && s !== 'am' && s !== 'pm' && /^[a-z]+$/.test(s);
}

// clock reads a time of day as [hour, minute], or null.
function clock(text) {
  let m = /^(\d{1,2})(?::(\d{2}))?\s*(am|pm)$/.exec(text);
  if (m) {
    const h = Number(m[1]);
    const min = m[2] ? Number(m[2]) : 0;
    if (h > 12 || min > 59) return null;
    return [(h % 12) + (m[3] === 'pm' ? 12 : 0), min];
  }
  m = /^(\d{1,2}):(\d{2})$/.exec(text);
  if (m && Number(m[1]) < 24 && Number(m[2]) < 60) return [Number(m[1]), Number(m[2])];
  return null;
}

// date reads a date as [year or 0, month, day], or null. A date with no year is the base's.
function date(text) {
  let m;
  let y;
  let mo;
  let d;
  if ((m =/^(\d{4})-(\d{2})-(\d{2})$/.exec(text))) [y, mo, d] = [m[1], m[2], m[3]];
  else if ((m = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/.exec(text))) [mo, d, y] = [m[1], m[2], m[3]];
  else if ((m = /^(\d{1,2})\/(\d{1,2})$/.exec(text))) [mo, d, y] = [m[1], m[2], 0];
  else return null;
  [y, mo, d] = [Number(y), Number(mo), Number(d)];
  if (mo < 1 || mo > 12 || d < 1 || d > 31) return null;
  const check = new Date(Date.UTC(y || 2000, mo - 1, d)); // reject 2/30
  if (check.getUTCMonth() !== mo - 1) return null;
  return [y, mo, d];
}

// parseWhen reads a moment typed as a clock time or as a date and a clock time. A clock time
// alone is on the date of base, which is when the route was posted, so "just now" is one
// keystroke and so is "a few minutes after I saw it".
export function parseWhen(s, base, tz) {
  s = s.trim().toLowerCase();
  const f = s.split(/\s+/);
  if (f.length > 1 && isZoneName(f[f.length - 1])) s = f.slice(0, -1).join(' '); // the zone shown after a time is the local one
  if (s === '') throw new Error('enter a time like 3:45pm or 15:45, or a date and time like 2026-11-02 3:45pm');
  const b = parts(base, tz);
  const c = clock(s);
  if (c) return zoned(b.year, b.month, b.day, c[0], c[1], 0, tz);
  const i = s.indexOf(' ');
  if (i > 0) {
    const d = date(s.slice(0, i));
    const t = clock(s.slice(i + 1).trim());
    if (d && t) return zoned(d[0] || b.year, d[1], d[2], t[0], t[1], 0, tz);
  }
  throw new Error(`"${s}" isn't a time: try 3:45pm or 15:45, or a date and time like 2026-11-02 3:45pm`);
}

// formatWhen is a moment as a clock time, with the date in front when it is not on the same day
// as ref (0 for none).
export function formatWhen(t, ref, tz) {
  const p = parts(t, tz);
  if (ref) {
    const r = parts(ref, tz);
    if (r.year === p.year && r.month === p.month && r.day === p.day) return clock12(p);
  }
  if (!ref || parts(ref, tz).year === p.year) return `${monthName(p.month)} ${p.day} ${clock12(p)}`;
  return `${ymd(p)} ${clock12(p)}`;
}

// whenInput is a moment as the Posted and Closed fields show it, with the zone
// ("2026-11-02 2:10pm EST"); parseWhen reads it. Blank for none.
export function whenInput(t, tz) {
  if (!t) return '';
  const p = parts(t, tz);
  return `${ymd(p)} ${clock12(p)} ${abbrev(t, tz)}`;
}

// postedText is a moment as "11/2 3:45p": short, since the table is wide. Blank for none.
export function postedText(t, tz) {
  if (!t) return '';
  const p = parts(t, tz);
  return `${p.month}/${p.day} ${p.hour % 12 || 12}:${String(p.minute).padStart(2, '0')}${p.hour < 12 ? 'a' : 'p'}`;
}
