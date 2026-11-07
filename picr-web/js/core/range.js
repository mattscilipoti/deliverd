// The posted-date range the table is limited to. By default it is today, in the time zone setting;
// the user can pick a range of dates or all dates. A route with no posted time is outside any
// range, so only "all dates" shows it.

import { parts, ymd, zoned } from './zone.js';

// A range is {mode: 'today' | 'range' | 'all', from, to}; from and to are dates (2026-11-02) and
// either may be blank in a range, meaning no limit on that side.
export const todayRange = () => ({ mode: 'today', from: '', to: '' });

const DATE = /^(\d{4})-(\d{2})-(\d{2})$/;

// parseDate reads 2026-11-02 into [year, month, day], or returns null.
export function parseDate(s) {
  const m = DATE.exec(s.trim());
  if (!m) return null;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const check = new Date(Date.UTC(y, mo - 1, d));
  return check.getUTCMonth() === mo - 1 && check.getUTCDate() === d ? [y, mo, d] : null;
}

// postedBounds is the first and last moment (ms) a route may have been posted at, 0 for no limit
// on that side, and the text that says what it is: {from, to, text}. now is the current time.
export function postedBounds(range, tz, now) {
  if (range.mode === 'all') return { from: 0, to: 0, text: '' };
  const day = (d, h, mi, s) => zoned(d[0], d[1], d[2], h, mi, s, tz);
  if (range.mode === 'today') {
    const p = parts(now, tz);
    const d = [p.year, p.month, p.day];
    return { from: day(d, 0, 0, 0), to: day(d, 23, 59, 59) + 999, text: 'posted today' };
  }
  const from = parseDate(range.from);
  const to = parseDate(range.to);
  const text = range.from && range.to ? (range.from === range.to ? `posted ${range.from}` : `posted ${range.from} to ${range.to}`)
    : range.from ? `posted from ${range.from}` : range.to ? `posted up to ${range.to}` : '';
  return { from: from ? day(from, 0, 0, 0) : 0, to: to ? day(to, 23, 59, 59) + 999 : 0, text };
}

// rangeError says why a range can't be used, or "".
export function rangeError(range) {
  if (range.mode !== 'range') return '';
  for (const v of [range.from, range.to]) if (v.trim() && !parseDate(v)) return `"${v}" isn't a date: use 2026-11-02`;
  if (range.from && range.to && range.from > range.to) return 'the first date is after the last';
  return '';
}

// todayText is today's date in the zone, for showing in the control.
export const todayText = (tz, now) => ymd(parts(now, tz));
