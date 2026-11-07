// Time in a named zone. picr sets Go's local zone from the timezone setting; here every function
// that shows a time or ends a day is given the zone name instead, so it is right wherever the
// browser is. Times are milliseconds since the epoch, and 0 means none.

const formatters = new Map();

function dtf(tz, opts) {
  const key = tz + JSON.stringify(opts);
  let f = formatters.get(key);
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', { timeZone: tz, hourCycle: 'h23', ...opts });
    formatters.set(key, f);
  }
  return f;
}

// parts is the wall-clock date and time of ms in tz.
export function parts(ms, tz) {
  const o = {};
  for (const p of dtf(tz, { year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' }).formatToParts(ms)) {
    if (p.type !== 'literal') o[p.type] = Number(p.value);
  }
  return { year: o.year, month: o.month, day: o.day, hour: o.hour % 24, minute: o.minute, second: o.second };
}

// offset is how far tz's clock is ahead of UTC at ms, in milliseconds.
function offset(ms, tz) {
  const p = parts(ms, tz);
  return Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - Math.floor(ms / 1000) * 1000;
}

// zoned is the moment when the clock in tz reads the given date and time. A time that does not
// exist (the clocks went forward) or happens twice (they went back) gets the usual earlier reading.
export function zoned(year, month, day, hour, minute, second, tz) {
  const wall = Date.UTC(year, month - 1, day, hour, minute, second);
  let t = wall - offset(wall, tz);
  t = wall - offset(t, tz);
  return t;
}

// endOfDay is 23:59:59 in tz on the day of ms.
export function endOfDay(ms, tz) {
  const p = parts(ms, tz);
  return zoned(p.year, p.month, p.day, 23, 59, 59, tz);
}

// abbrev is the zone's short name at ms: EST, EDT.
export function abbrev(ms, tz) {
  const p = dtf(tz, { timeZoneName: 'short' }).formatToParts(ms).find((x) => x.type === 'timeZoneName');
  return p ? p.value : tz;
}

// validZone reports whether tz is a zone name the browser knows.
export function validZone(tz) {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: tz });
    return true;
  } catch {
    return false;
  }
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
export const monthName = (m) => MONTHS[m - 1];

const pad = (n) => String(n).padStart(2, '0');

// clock12 is the time of day as 3:04pm.
export function clock12(p) {
  return `${p.hour % 12 || 12}:${pad(p.minute)}${p.hour < 12 ? 'am' : 'pm'}`;
}

// ymd is the date as 2026-11-02.
export function ymd(p) {
  return `${p.year}-${pad(p.month)}-${pad(p.day)}`;
}

// shortDate is yy-mm-dd (26-11-01), the date style beside the costs.
export function shortDate(ms, tz) {
  const p = parts(ms, tz);
  return `${pad(p.year % 100)}-${pad(p.month)}-${pad(p.day)}`;
}
