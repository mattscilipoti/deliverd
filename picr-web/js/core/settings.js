// Vehicle and cost settings (mpg, gas, IRS rate, wear, home state/city/ZIP): defaults, validation,
// net-pay maths, the stale-costs warning, and the line beside each cost saying where it came from.
// Ported from picr's settings.go and overrides.go. The defaults are dated and sourced in picr's
// COSTS.md; refresh them yearly.

import { fixed, HOUR } from './parse.js';
import { totalDuration, totalMiles } from './route.js';
import { DEFAULT_HOME_STATE, normalizeState } from './states.js';
import { shortDate, validZone } from './zone.js';

// CostBasis is how a route's driving cost is worked out for its net pay. The numbers are saved,
// so add new bases at the end.
export const Basis = { IRS: 0, Gas: 1, Estimate: 2 };

export function basisName(b) {
  return b === Basis.Gas ? 'gas only' : b === Basis.Estimate ? 'estimate (gas + wear)' : 'IRS rate';
}

// nextBasis is the x key's order: estimate, IRS rate, gas only, and round again.
export function nextBasis(b) {
  return b === Basis.Estimate ? Basis.IRS : b === Basis.IRS ? Basis.Gas : Basis.Estimate;
}

// Defaults. The gas price and IRS rate go stale; edit them on the costs screen rather than here.
export const DEFAULT_EPA_MPG = 41; // EPA combined, 2013 Prius v, fueleconomy.gov, read 2026-11-01 (the first-published rating, 42, is in picr/COSTS.md)
export const DEFAULT_MPG = 41; // the user's own average, reported 2026-10-31
export const DEFAULT_GAS_PER_GAL = 4.0896; // AAA average regular, Washington DC metro area, 2026-10-31
export const DEFAULT_IRS_PER_MILE = 0.76; // IRS business rate, Jul 1 - Dec 31 2026 (Announcement 2026-11)
// A rough allowance for a 2013 Prius v past 150,000 miles, not counting fuel, insurance,
// registration or depreciation. The midpoint of two estimates that disagree (about 12.6 c/mi and
// about 23.8 c/mi, both with a 2.5 c/mi battery reserve); details in picr/COSTS.md.
export const DEFAULT_WEAR_PER_MILE = 0.18;
export const DEFAULT_TIMEZONE = 'America/New_York';

export const MPG_REPORTED = Date.UTC(2026, 9, 31); // when you reported your own average
export const EPA_RETRIEVED = Date.UTC(2026, 10, 1); // when the EPA rating was read
export const DEFAULTS_UPDATED = Date.UTC(2026, 9, 31); // when the default gas price and IRS rate were looked up

// How long the costs can go without being saved before the main screen warns.
export const COSTS_STALE_MONTHS = 3;

export function defaultSettings() {
  return {
    mpg: DEFAULT_MPG,
    gasPerGal: DEFAULT_GAS_PER_GAL,
    irsPerMile: DEFAULT_IRS_PER_MILE,
    wearPerMile: DEFAULT_WEAR_PER_MILE,
    homeState: DEFAULT_HOME_STATE,
    homeCity: '',
    homeZip: '',
    timezone: DEFAULT_TIMEZONE,
    basis: Basis.Estimate,
    // When each cost was last changed by hand (0: never, so the default stands).
    mpgSetAt: 0,
    gasSetAt: 0,
    irsSetAt: 0,
    wearSetAt: 0,
    // updatedAt is when the numbers were last saved on the costs screen; 0 means unknown.
    updatedAt: DEFAULTS_UPDATED,
  };
}

// validateSettings throws why the numbers would break the cost maths.
export function validateSettings(s) {
  for (const v of [s.mpg, s.gasPerGal, s.irsPerMile, s.wearPerMile]) {
    if (!Number.isFinite(v) || v < 0) throw new Error('settings must be non-negative numbers');
  }
  if (s.mpg <= 0) throw new Error('mpg must be more than zero');
  if (s.timezone && !validZone(s.timezone)) throw new Error('timezone must be a name like America/New_York');
  if (s.homeState && normalizeState(s.homeState) !== s.homeState) {
    throw new Error('home state must be a two-letter US state code like MD');
  }
  if (s.homeZip && !/^\d{5}$/.test(s.homeZip)) throw new Error('home ZIP must be five digits');
  if (![Basis.IRS, Basis.Gas, Basis.Estimate].includes(s.basis)) throw new Error('unknown cost basis');
}

export const gasCost = (s, miles) => (s.mpg <= 0 ? 0 : (miles / s.mpg) * s.gasPerGal);
export const irsCost = (s, miles) => miles * s.irsPerMile;

// cost is the driving cost of miles on the chosen basis.
export function cost(s, miles) {
  if (s.basis === Basis.Gas) return gasCost(s, miles);
  if (s.basis === Basis.Estimate) return gasCost(s, miles) + miles * s.wearPerMile;
  return irsCost(s, miles);
}

// net is the pay less the cost of every mile driven, the route's and the travel to it.
export const net = (s, r) => r.pay - cost(s, totalMiles(r));

// netPerHour spreads the net pay over the route's time and the travel time.
export const netPerHour = (s, r) => net(s, r) / (totalDuration(r) / HOUR);

// staleWarning is a warning when the costs were last saved more than COSTS_STALE_MONTHS before
// now, or have no date; otherwise "".
export function staleWarning(s, now) {
  if (!s.updatedAt) return 'Costs have no update date. Check gas and the IRS rate (g), then save.';
  const limit = new Date(s.updatedAt);
  limit.setUTCMonth(limit.getUTCMonth() + COSTS_STALE_MONTHS);
  if (now > limit.getTime()) {
    return `Costs last updated ${new Date(s.updatedAt).toISOString().slice(0, 10)}, over ${COSTS_STALE_MONTHS} months ago. Check gas and the IRS rate (g), then save.`;
  }
  return '';
}

// describeSettings says how net pay is worked out, for the table.
export function describeSettings(s) {
  const f3 = (v) => fixed(v, 3);
  if (s.basis === Basis.Gas) {
    return `Net = pay - gas ($${fixed(s.gasPerGal, 2)}/gal at ${s.mpg} mpg = $${f3(gasCost(s, 1))}/mi) (against IRS $${f3(s.irsPerMile)}/mi), travel included`;
  }
  if (s.basis === Basis.Estimate) {
    return `Net = pay - gas ($${f3(gasCost(s, 1))}/mi) - wear ($${f3(s.wearPerMile)}/mi) = $${f3(cost(s, 1))}/mi (against IRS $${f3(s.irsPerMile)}/mi), travel included`;
  }
  return `Net = pay - IRS rate ($${f3(s.irsPerMile)}/mi), travel included`;
}

// --- where each cost came from (picr's overrides.go) ---

// delta is "Δ +4 (+9.8%)" for value against ref, or "Δ 0 (0%)" when they are the same to the
// precision shown. format writes an amount without a sign.
export function delta(ref, value, format) {
  if (format(value) === format(ref)) return { text: 'Δ 0 (0%)', differs: false };
  const sign = value < ref ? '-' : '+';
  const pct = ref !== 0 ? `${sign}${fixed(((Math.abs(value - ref) / Math.abs(ref)) * 100), 1)}%` : 'n/a';
  return { text: `Δ ${sign}${format(Math.abs(value - ref))} (${pct})`, differs: true };
}

const dollars = (f) => `$${fixed(f, 2)}`;
const cents = (f) => `$${fixed(f, 3)}`;
const mpgFmt = (f) => String(Math.round(f * 10) / 10);

// costLine builds "User date, SRC ref date, Δ diff (pct)" for one cost; parts that don't apply
// are left out. typed is the text in the field now.
function costLine(c, now, tz) {
  const v = c.typed.trim() === '' ? NaN : Number(c.typed);
  const parts = [];
  if (c.manual) {
    let date = c.manualDefault;
    if (!Number.isNaN(v) && c.deltaFmt(v) !== c.deltaFmt(c.saved)) date = shortDate(now, tz); // changed here, not saved yet
    else if (c.setAt) date = shortDate(c.setAt, tz);
    parts.push(`User ${date || shortDate(now, tz)}`);
  }
  parts.push(`${c.label} ${c.format(c.ref)} ${c.refDate}`);
  let differs = false;
  if (!Number.isNaN(v)) {
    const d = delta(c.ref, v, c.deltaFmt);
    differs = d.differs;
    parts.push(d.text);
  }
  return { text: parts.join(', '), differs };
}

// costNotes has the line for each of the costs screen's number fields (mpg, gas, IRS rate, wear),
// as typed now: typed is {mpg, gasPerGal, irsPerMile, wearPerMile} as strings.
export function costNotes(s, typed, now) {
  const tz = s.timezone;
  const same = (text, ref, f) => text.trim() !== '' && f(Number(text)) === f(ref);
  const defaults = shortDate(DEFAULTS_UPDATED, 'UTC');
  const gas = {
    typed: typed.gasPerGal, saved: s.gasPerGal, setAt: s.gasSetAt, label: 'AAA', ref: DEFAULT_GAS_PER_GAL,
    refDate: defaults, format: dollars, deltaFmt: dollars,
  };
  if (s.gasRef > 0) Object.assign(gas, { label: 'EIA', ref: s.gasRef, refDate: shortDate(s.gasFetched, tz) });
  gas.manual = !same(typed.gasPerGal, gas.ref, dollars);
  return {
    mpg: costLine({
      typed: typed.mpg, saved: s.mpg, setAt: s.mpgSetAt, manual: true, manualDefault: shortDate(MPG_REPORTED, 'UTC'),
      label: 'EPA', ref: DEFAULT_EPA_MPG, refDate: shortDate(EPA_RETRIEVED, 'UTC'), format: mpgFmt, deltaFmt: mpgFmt,
    }, now, tz),
    gasPerGal: costLine(gas, now, tz),
    irsPerMile: costLine({
      typed: typed.irsPerMile, saved: s.irsPerMile, setAt: s.irsSetAt, manual: !same(typed.irsPerMile, DEFAULT_IRS_PER_MILE, cents),
      label: 'IRS', ref: DEFAULT_IRS_PER_MILE, refDate: defaults, format: cents, deltaFmt: cents,
    }, now, tz),
    wearPerMile: costLine({
      typed: typed.wearPerMile, saved: s.wearPerMile, setAt: s.wearSetAt, manual: !same(typed.wearPerMile, DEFAULT_WEAR_PER_MILE, cents),
      label: 'Est.', ref: DEFAULT_WEAR_PER_MILE, refDate: defaults, format: cents, deltaFmt: cents,
    }, now, tz),
  };
}

// markSetByHand records today as the date of each cost the save changed to something other than
// its source's number, and clears the date of one changed back. It changes next.
export function markSetByHand(old, next, now) {
  const stamp = (o, n, ref, key) => {
    if (o === n) return;
    next[key] = n === ref ? 0 : now;
  };
  stamp(old.mpg, next.mpg, DEFAULT_MPG, 'mpgSetAt');
  stamp(old.gasPerGal, next.gasPerGal, next.gasRef > 0 ? next.gasRef : DEFAULT_GAS_PER_GAL, 'gasSetAt');
  stamp(old.irsPerMile, next.irsPerMile, DEFAULT_IRS_PER_MILE, 'irsSetAt');
  stamp(old.wearPerMile, next.wearPerMile, DEFAULT_WEAR_PER_MILE, 'wearSetAt');
}
