// Reading and writing the form's values: money, numbers, durations, fit and yes/no, and how money
// and durations are shown. Ported from picr's route.go. A value that does not read throws an Error
// whose message is the reason, which the form shows on its error line. Durations are milliseconds.

export const MIN = 60000;
export const HOUR = 3600000;

export const Fit = { Unknown: 0, Easy: 1, Tight: 2, No: 3, Unsure: 4 }; // later ones last, so saved files keep their values

export function fitString(f) {
  return ['', 'easy', 'tight', 'no', 'unsure'][f] ?? '';
}

const FLOAT = /^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i;
const INT = /^[+-]?\d+$/;

// number reads a decimal the way Go's ParseFloat does (no hex, no blanks), or NaN.
function number(s) {
  s = s.trim();
  return FLOAT.test(s) ? Number(s) : NaN;
}

// atoi reads a whole number, or NaN.
function atoi(s) {
  s = s.trim();
  return INT.test(s) ? Number(s) : NaN;
}

// parseMoney reads dollars such as "45", "$45.50" or "1,200".
export function parseMoney(s) {
  s = s.trim().replace(/^\$/, '').replaceAll(',', '');
  const v = number(s);
  if (!Number.isFinite(v) || v < 0) throw new Error('pay must be a dollar amount like 45.50');
  return v;
}

// parseNumber reads a non-negative decimal such as a mile count or a weight.
export function parseNumber(s, what) {
  const v = number(s);
  if (!Number.isFinite(v) || v < 0) throw new Error(`${what} must be a number`);
  return v;
}

const DURATION_RE = /^(?:(\d+)\s*h)?\s*:?\s*(?:(\d+)\s*m?)?$/;

// parseDuration reads "1h:30m", "1h30m", "1h", "45m", "1:30" or "5 39" (hours and minutes), or a
// bare number of minutes, as milliseconds.
export function parseDuration(s) {
  const bad = new Error('duration must look like 1h:30m');
  s = s.trim().toLowerCase();
  if (s === '') throw bad;
  let h = 0;
  let m = 0;
  const f = s.split(/\s+/);
  if (f.length === 2 && !/[h:]/.test(s)) {
    // "5 39" is 5h39m.
    h = atoi(f[0]);
    m = atoi(f[1].replace(/m$/, ''));
    if (Number.isNaN(h) || Number.isNaN(m)) throw bad;
  } else if (!s.includes('h') && s.includes(':')) {
    const i = s.indexOf(':');
    h = atoi(s.slice(0, i));
    m = atoi(s.slice(i + 1).trim().replace(/m$/, ''));
    if (Number.isNaN(h) || Number.isNaN(m)) throw bad;
  } else {
    const g = DURATION_RE.exec(s);
    if (!g) throw bad;
    if (g[1]) h = Number(g[1]);
    if (g[2]) m = Number(g[2]); // a bare number with no h is minutes; so is a trailing m
  }
  if (h < 0 || m < 0 || h > 99 || m > 5999) throw bad;
  const d = h * HOUR + m * MIN;
  if (d <= 0) throw new Error('duration must be more than zero');
  return d;
}

// formatDuration is the inverse of parseDuration: 1h:05m, or 45m under an hour.
export function formatDuration(ms) {
  const mins = Math.round(ms / MIN);
  if (mins < 60) return `${mins}m`;
  return `${Math.floor(mins / 60)}h:${String(mins % 60).padStart(2, '0')}m`;
}

// parseFit reads "", "easy"/"e", "tight"/"t", "no"/"n" (does not fit) or "unsure"/"u" (not known; "?", "n/a" and "na" too).
export function parseFit(s) {
  switch (s.trim().toLowerCase()) {
    case '': return Fit.Unknown;
    case 'e': case 'easy': return Fit.Easy;
    case 't': case 'tight': return Fit.Tight;
    case 'n': case 'no': return Fit.No;
    case 'u': case 'unsure': case '?': case 'n/a': case 'na': return Fit.Unsure;
  }
  throw new Error('fit must be easy, tight, no or unsure (e, t, n, u)');
}

// parseBool reads "", "y"/"yes" or "n"/"no"; blank means no.
export function parseBool(s, what) {
  switch (s.trim().toLowerCase()) {
    case '': case 'n': case 'no': return false;
    case 'y': case 'yes': return true;
  }
  throw new Error(`${what} must be y or n`);
}

// parseWhole reads a whole number of 1 or more (deliveries, items).
export function parseWhole(s, what) {
  const n = atoi(s);
  if (Number.isNaN(n) || n < 1) throw new Error(`${what} must be a whole number, 1 or more`);
  return n;
}

// fixed is x with d decimals, as Go's %.Nf writes it: a value exactly halfway between two
// roundings goes to the even one (14.5 is "14"), where toFixed goes up, so picr and picr-web show
// the same numbers.
export function fixed(x, d) {
  const abs = Math.abs(x);
  const long = abs.toFixed(Math.min(100, d + 30)); // the exact decimal expansion, as far as a tie can show
  const cut = long.indexOf('.') + (d > 0 ? d + 1 : 0);
  if (!/^50*$/.test(long.slice(cut + (d > 0 ? 0 : 1)))) return x.toFixed(d);
  const down = long.slice(0, cut);
  const even = Number(down[down.length - 1]) % 2 === 0;
  return (x < 0 ? '-' : '') + (even ? down : abs.toFixed(d));
}

// money is dollars with cents, a minus sign in front of a loss: $45.00, -$3.10.
export function money(f) {
  return f < 0 ? `-$${fixed((-f), 2)}` : `$${fixed(f, 2)}`;
}

// smallMoney is a dollar value in whole dollars, for the columns that matter less.
export function smallMoney(f) {
  if (f < 0 && Math.round(-f) > 0) return `-$${fixed((-f), 0)}`;
  return `$${fixed(Math.abs(f), 0)}`;
}

// count formats a delivery count: whole numbers as they are, an average with a decimal.
export function count(f) {
  return Number.isInteger(f) ? String(f) : fixed(f, 1);
}

// trim writes a number with no trailing zeros, as the form shows it after reading it.
export function trim(f) {
  return String(f);
}

// superscript returns n (1-9) as a superscript digit, or a space for anything else.
export function superscript(n) {
  return n >= 1 && n <= 9 ? '¹²³⁴⁵⁶⁷⁸⁹'[n - 1] : ' ';
}
