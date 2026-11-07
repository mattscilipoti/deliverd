// Alerts: the checks that flag a route to review, their symbols and colours, and the warning
// texts. Ported from picr's warnings.go. Alerts are things to review, not errors: the route is
// still counted.

import { cfg } from './config.js';
import { Fit, fixed, formatDuration, money, superscript } from './parse.js';
import { Sort, tableColumns } from './columns.js';
import { duplicateFields } from './dups.js';
import { cellWidth, compact } from './label.js';
import { ranked, noFilter } from './rank.js';
import { hours, itemCount, missing as missingFields, perHour, perMile, travelKept, veryHeavy, heavy, totalDuration, totalMiles } from './route.js';
import { basisName, net, netPerHour } from './settings.js';
import { displayPlace } from './states.js';
import { median, side, statsOf } from './stats.js';

// AlertKind says what a warning is about; each has its own symbol. The order is the order the
// symbols are shown in (red first, then these).
export const Alert = {
  Heavy: 0, Duplicate: 1, Speed: 2, LowNet: 3, Pace: 4, Many: 5, Fit: 6, Outlier: 7, Deviation: 8,
  Travel: 9, Inconsistent: 10, Loop: 11, Missing: 12, Required: 13, Tight: 14, NoFit: 15,
};
const NUM_ALERT_KINDS = 16;

const HEAVY_MARK = '☍'; // looks like a barbell, for every weight issue
export const FIT_MARK = '☈';

const SYMBOLS = [HEAVY_MARK, '⧉', '↯', '$', '⧖', '⋮', FIT_MARK, '$', '⇅', '⇢', HEAVY_MARK, '↻', '?', '∅', '⊟', '⊘'];
const NAMES = ['heavy item', 'possible duplicate', 'implausible speed', 'low net pay', 'too few minutes per delivery',
  'many deliveries', 'fit contradicts the load', 'pay far above the others', 'outside the norm', 'travel eats the pay',
  'details that do not add up', 'origin and destination are the same', 'missing info on a top route',
  'missing required info', 'tight fit', 'does not fit'];

// alertSymbol is the one-cell symbol shown for the kind. Some kinds share one and are told apart
// by colour: the two weight alerts are both the barbell, and the two money alerts are both a $.
export const alertSymbol = (k) => SYMBOLS[k];
export const alertName = (k) => NAMES[k];

// An alert level is how an alert is drawn. Every alert is yellow (worth a look) unless levelFor
// gives it a reason to be red, or gold for pay that looks too good.
export const Level = { Review: 0, Bad: 1, Check: 2 };
export const LEVEL_CLASS = ['review', 'bad', 'check'];

// levelFor is the only place that decides an alert's colour. Yellow is the default, so a new
// alert kind needs no entry here. The exceptions are red: net pay under netPerHourBad an hour
// (which includes losing money), a heaviest item over redHeavyLb, travel that leaves less than
// travelBadKept of the pay, a fit that is no, and details that cannot be true; gold: pay far
// above the others.
export function levelFor(k, r, s) {
  if (k === Alert.LowNet && netPerHour(s, r) < cfg.netPerHourBad) return Level.Bad;
  if (k === Alert.Heavy && veryHeavy(r)) return Level.Bad;
  if (k === Alert.Travel && travelKept(r) < cfg.travelBadKept) return Level.Bad;
  if (k === Alert.NoFit || k === Alert.Inconsistent) return Level.Bad;
  if (k === Alert.Outlier) return Level.Check;
  return Level.Review;
}

// moneyCellLevel is the colour the Net/hr cell takes from the money alerts on its row, so the
// cell and the $ always agree: the alert's own colour, with red winning if there is a red one, and
// otherwise low net pay (yellow) before pay far above the others (gold). null when the row has
// neither.
export function moneyCellLevel(kinds, r, s) {
  let level = null;
  for (const k of [Alert.LowNet, Alert.Outlier]) {
    if (!kinds.includes(k)) continue;
    const lv = levelFor(k, r, s);
    if (lv === Level.Bad) return lv;
    if (level === null) level = lv;
  }
  return level;
}

function joinAnd(items) {
  if (items.length <= 1) return items.join('');
  return `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`;
}

// duplicates flags pairs of the displayed routes (order, indexes into routes, best first) where
// at least duplicateMatches of the pay, miles, time and deliveries match.
function duplicates(routes, order) {
  const out = [];
  for (let p = 0; p < order.length; p++) {
    for (let q = p + 1; q < order.length; q++) {
      const { matched, differ } = duplicateFields(routes[order[p]], routes[order[q]]);
      if (matched.length < cfg.duplicateMatches) continue;
      let text = `#${p + 1} and #${q + 1} may be duplicates: ${joinAnd(matched)} match`;
      if (differ.length) text += `; ${differ.join(', ')}`;
      out.push({ kind: Alert.Duplicate, ranks: [p + 1, q + 1], text: `${text}. Review.`, level: Level.Review });
    }
  }
  return out;
}

// samePlace reports whether two places are the same once spaces, case and the state's spelling
// are ignored.
function samePlace(a, b) {
  const ca = compact(a, '').toLowerCase();
  const cb = compact(b, '').toLowerCase();
  return ca !== '' && ca === cb;
}

// lowNetText says what the route nets per hour: whether it loses money or just pays little.
function lowNetText(r, s) {
  const nph = netPerHour(s, r);
  const n = net(s, r);
  if (n < 0) return `loses money: net ${money(n)}, ${money(nph)}/hr, on the ${basisName(s.basis)} basis.`;
  return `nets only ${money(nph)}/hr on the ${basisName(s.basis)} basis, under the ${money(cfg.netPerHourWarn)}/hr minimum.`;
}

// travelText says how much of the pay the travel leaves, for whichever of time and distance is
// below travelWarnKept.
function travelText(r) {
  const parts = [];
  if (r.travelDuration > 0) {
    const kept = r.duration / totalDuration(r);
    if (kept < cfg.travelWarnKept) {
      parts.push(`${formatDuration(r.travelDuration)} of travel on a ${formatDuration(r.duration)} route leaves ${fixed((kept * 100), 0)}% of the hourly pay`);
    }
  }
  if (r.travelMiles > 0) {
    const kept = r.miles / totalMiles(r);
    if (kept < cfg.travelWarnKept) {
      parts.push(`${fixed(r.travelMiles, 1)} mi of travel on a ${fixed(r.miles, 1)} mi route leaves ${fixed((kept * 100), 0)}% of the pay per mile`);
    }
  }
  return `has travel that eats the pay: ${parts.join('; ')}.`;
}

// deviations names the columns where route r is far above or below the rest, most extreme first
// (the money columns are left out: the two $ alerts speak for them), each with its value and the
// typical (median) one: "Miles 45 (typical 15)". That leaves miles, time and deliveries.
function deviations(cols, stats, r) {
  const hits = [];
  cols.forEach((c, ci) => {
    const v = c.num(r);
    if (c.money || side(stats[ci], v) === 0) return;
    // How many middle-half widths from the median; a column with no spread counts by the value alone.
    const width = Math.max(stats[ci].q3 - stats[ci].q1, 1e-9);
    hits.push({
      text: `${c.name} ${c.format(v)} (typical ${c.format(stats[ci].median)})`,
      score: Math.abs(v - stats[ci].median) / width,
    });
  });
  hits.sort((a, b) => b.score - a.score); // stable
  return hits.map((h) => h.text);
}

const g = (n) => String(n); // Go's %g for the whole-ish numbers weights are typed as

// warnings are the things worth a second look in the displayed routes (order: indexes into
// routes, best first), in row order: a line sorts by the lowest row it is about, so a duplicate
// pair "#4 and #6" sorts as 4; within a row, red first.
export function warnings(routes, order, s) {
  const out = duplicates(routes, order);
  const add = (k, pos, text) => {
    out.push({ kind: k, ranks: [pos + 1], text: `#${pos + 1} ${text}`, level: levelFor(k, routes[order[pos]], s) });
  };

  const medHour = median(order.map((i) => perHour(routes[i])));
  const medMile = median(order.map((i) => perMile(routes[i])));

  // Each column's typical values over the routes shown, for the outside-the-norm check.
  const cols = tableColumns(s);
  const stats = cols.map((c) => statsOf(order.map((i) => c.num(routes[i]))));

  // The top routes by net $/hr among those shown (never one that doesn't fit).
  const shown = order.map((i) => routes[i]);
  const top = new Set();
  for (const p of ranked(shown, Sort.NetPerHour, noFilter(), s)) {
    if (top.size >= Math.min(cfg.topRoutesMarked, 9)) break;
    if (shown[p].fit !== Fit.No) top.add(p);
  }

  order.forEach((i, p) => {
    const r = routes[i];
    if (r.fit === Fit.Tight) add(Alert.Tight, p, 'is a tight fit: it will be a squeeze.');
    else if (r.fit === Fit.No) add(Alert.NoFit, p, 'does not fit in the car.');
    if (heavy(r)) {
      if (veryHeavy(r)) add(Alert.Heavy, p, `has a ${g(r.heaviestLb)} lb heaviest item, over the ${g(cfg.redHeavyLb)} lb limit.`);
      else add(Alert.Heavy, p, `has a ${g(r.heaviestLb)} lb heaviest item (${cfg.heavyLb} lb or more is flagged).`);
    }
    const mph = r.miles / hours(r.duration);
    if (mph > cfg.maxPlausibleMph || mph < cfg.minPlausibleMph) {
      add(Alert.Speed, p, `covers ${fixed(r.miles, 1)} mi in ${formatDuration(r.duration)}, ${fixed(mph, 0)} mph: check the miles or the time.`);
    }
    if (netPerHour(s, r) < cfg.netPerHourWarn) add(Alert.LowNet, p, lowNetText(r, s));
    const per = r.duration / 60000 / r.deliveries;
    if (per < cfg.minMinutesPerDelivery) {
      add(Alert.Pace, p, `has ${r.deliveries} deliveries in ${formatDuration(r.duration)}, ${fixed(per, 1)} min each: check the duration or the count.`);
    }
    if (veryHeavy(r) && r.fit === Fit.Easy) add(Alert.Fit, p, `is marked an easy fit but its heaviest item is ${g(r.heaviestLb)} lb.`);
    if (r.deliveries > cfg.manyDeliveries) {
      add(Alert.Many, p, `has ${r.deliveries} deliveries, more than ${cfg.manyDeliveries}: a lot of stops to get through.`);
    }
    if (itemCount(r) > cfg.maxItemsInCar && r.fit !== Fit.No) {
      if (r.items > 0) add(Alert.Fit, p, `has ${r.items} items, more than the roughly ${cfg.maxItemsInCar} boxed items a Prius v holds.`);
      else add(Alert.Fit, p, `has ${r.deliveries} deliveries, so at least that many items: more than the roughly ${cfg.maxItemsInCar} boxed items a Prius v holds.`);
    }
    if (r.totalLb > cfg.maxCargoLb && r.fit !== Fit.No) {
      add(Alert.Fit, p, `weighs ${g(r.totalLb)} lb in all, more than the roughly ${g(cfg.maxCargoLb)} lb a Prius v carries with a driver.`);
    }
    if (r.maxDimIn > cfg.maxLengthIn && r.fit !== Fit.No) {
      add(Alert.Fit, p, `has an item ${g(r.maxDimIn)} in long, more than the roughly ${g(cfg.maxLengthIn)} in a Prius v takes with the seats down.`);
    }
    if (r.heaviestLb > 0 && r.totalLb > 0 && r.heaviestLb > r.totalLb) {
      add(Alert.Inconsistent, p, `has a heaviest item of ${g(r.heaviestLb)} lb but only ${g(r.totalLb)} lb in all: one of the two is wrong.`);
    }
    if (travelKept(r) < cfg.travelWarnKept) add(Alert.Travel, p, travelText(r));
    if (veryHeavy(r) && r.multiPickup) add(Alert.Fit, p, `is a multi-pickup route with a ${g(r.heaviestLb)} lb item.`);
    if (order.length >= cfg.outlierMinRoutes) {
      const why = [];
      if (medHour > 0 && perHour(r) > cfg.outlierFactor * medHour) {
        why.push(`${money(perHour(r))}/hr is ${fixed((perHour(r) / medHour), 1)}x the median ${money(medHour)}`);
      }
      if (medMile > 0 && perMile(r) > cfg.outlierFactor * medMile) {
        why.push(`${money(perMile(r))}/mi is ${fixed((perMile(r) / medMile), 1)}x the median ${money(medMile)}`);
      }
      if (why.length) add(Alert.Outlier, p, `pays far above the others (${why.join(', ')}): check the pay, miles or time.`);
    }
    const dev = deviations(cols, stats, r);
    if (dev.length) add(Alert.Deviation, p, `is outside the norm: ${dev.join(', ')}.`);
    const miss = missingFields(r);
    if (miss.length) add(Alert.Required, p, `is missing required info: ${miss.join(', ')}.`);
    if (samePlace(r.origin ?? '', r.destination ?? '')) add(Alert.Loop, p, `starts and ends at ${displayPlace(r.origin)}: a round trip?`);
    if (top.has(p)) {
      const m = [];
      if (!r.fit) m.push('fit');
      if (!r.heaviestLb) m.push('heaviest item');
      if (m.length) add(Alert.Missing, p, `is a top route with no ${m.join(' or ')}: check before taking it.`);
    }
  });
  // In row order, by the lowest row a line is about. Within a row the red ones come first, as
  // they do in the alerts column, and the kind breaks the rest.
  return out
    .map((w, n) => [w, n])
    .sort((a, b) => {
      const [x, y] = [a[0], b[0]];
      if (x.ranks[0] !== y.ranks[0]) return x.ranks[0] - y.ranks[0];
      const bx = x.level === Level.Bad;
      const by = y.level === Level.Bad;
      if (bx !== by) return bx ? -1 : 1;
      return x.kind - y.kind || a[1] - b[1];
    })
    .map((x) => x[0]);
}

// rowAlerts lists, for each displayed position (starting at 1), the kinds of alert on that row,
// in kind order and without repeats.
export function rowAlerts(ws) {
  const seen = new Map();
  for (const w of ws) {
    for (const r of w.ranks) {
      if (!seen.has(r)) seen.set(r, new Set());
      seen.get(r).add(w.kind);
    }
  }
  const out = new Map();
  for (const [r, kinds] of seen) {
    const list = [];
    for (let k = 0; k < NUM_ALERT_KINDS; k++) if (kinds.has(k)) list.push(k);
    out.set(r, list);
  }
  return out;
}

const badgesWidth = (bs) => bs.reduce((n, b) => n + cellWidth(b.text), 0);
const UNSEEN_WIDTH = 2; // the count of left-out alerts: ⁺ and a digit

// unseenMark is the count of alerts left out of a row, as a superscript plus and digit: ⁺3. Ten or
// more is ⁺⁺.
const unseenMark = (n) => (n > 9 ? '⁺⁺' : `⁺${superscript(n)}`);

// rowBadges is what a route shows in the alerts column: one symbol for each of its kinds, the red
// ones first and then the rest in kind order, so that if the row is cut a red one is still shown.
// When they don't fit in maxAlertCells, as many whole symbols as fit beside a two-cell count are
// kept, followed by the count of those left out. Pass cells = Infinity to keep them all.
export function rowBadges(r, kinds, s, cells = cfg.maxAlertCells) {
  const seen = new Set();
  const out = [];
  for (const k of kinds) {
    if (seen.has(k)) continue;
    seen.add(k);
    out.push({ text: alertSymbol(k), level: levelFor(k, r, s), kind: k });
  }
  // Red first; the sort is stable, so each group keeps its kind order.
  const red = out.filter((b) => b.level === Level.Bad);
  const rest = out.filter((b) => b.level !== Level.Bad);
  const all = [...red, ...rest];
  if (badgesWidth(all) <= cells) return all;
  let kept = all;
  while (kept.length > 0 && badgesWidth(kept) > cells - UNSEEN_WIDTH) kept = kept.slice(0, -1);
  return [...kept, { text: unseenMark(all.length - kept.length), dim: true, level: Level.Review }];
}
