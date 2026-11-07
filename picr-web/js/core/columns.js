// The table's numeric columns: their headings, formats and values for a route under the current
// settings. Ported from picr's columns.go.

import { count, fixed, formatDuration, money, smallMoney, HOUR } from './parse.js';
import { perDelivery, perHour, perMile, hours } from './route.js';
import { cost, net, netPerHour } from './settings.js';
import { postedText } from './when.js';

// SortKey is what the route list is ranked by, best first, in the order of the table's columns,
// which is the order the s key cycles in.
export const Sort = {
  NetPerHour: 0, PerHour: 1, Net: 2, Pay: 3, Posted: 4, Miles: 5, Duration: 6, Deliveries: 7, PerMile: 8, PerDelivery: 9,
};
export const NUM_SORT_KEYS = 10;
export const NO_KEY = NUM_SORT_KEYS; // a column with no sort of its own

export const SORT_NAMES = ['net $/hr', '$/hr', 'net pay', 'total pay', 'posted (newest first)',
  'miles (fewest first)', 'duration (shortest first)', 'deliveries (fewest first)', '$/mile', '$/delivery'];

// sortArrow marks k's table column: ▼ when the biggest value is first, ▲ when the smallest is.
export function sortArrow(k) {
  return sortIsMoney(k) || k === Sort.Posted ? '▼' : '▲';
}

// sortIsMoney reports whether k ranks by dollars, so the tie tolerance applies.
export function sortIsMoney(k) {
  return ![Sort.Miles, Sort.Duration, Sort.Deliveries, Sort.Posted].includes(k);
}

// sortValue is what the routes are ranked on, with s for net pay; higher is better. Miles,
// duration and deliveries are negated so the fewest or shortest comes first.
export function sortValue(k, r, s) {
  switch (k) {
    case Sort.PerMile: return perMile(r);
    case Sort.PerDelivery: return perDelivery(r);
    case Sort.Pay: return r.pay;
    case Sort.Posted: return r.postedAt ? r.postedAt / 1000 : 0; // routes with no time sort last
    case Sort.Net: return net(s, r);
    case Sort.NetPerHour: return netPerHour(s, r);
    case Sort.Miles: return -r.miles;
    case Sort.Duration: return -hours(r.duration);
    case Sort.Deliveries: return -r.deliveries;
    default: return perHour(r);
  }
}

// postedNum is when a route was posted as seconds, 0 for a route saved before the time was kept.
const postedNum = (r) => (r.postedAt ? r.postedAt / 1000 : 0);

// tableColumns are the numeric columns, left to right; s supplies the costs behind net pay and
// the zone Posted is shown in. money columns are in dollars: the outside-the-norm alert leaves
// them to the $ alerts. small columns are diminished: dim, and in whole dollars.
export function tableColumns(s) {
  const tz = s.timezone;
  return [
    { name: 'Net/hr', key: Sort.NetPerHour, num: (r) => netPerHour(s, r), format: money, money: true },
    { name: 'Rte/hr', key: NO_KEY, num: (r) => (r.pay - cost(s, r.miles)) / hours(r.duration), format: smallMoney, money: true, small: true },
    { name: '$/hr', key: Sort.PerHour, num: perHour, format: smallMoney, money: true, small: true },
    { name: 'Net Pay', key: Sort.Net, num: (r) => net(s, r), format: money, money: true },
    { name: 'Pay', key: Sort.Pay, num: (r) => r.pay, format: money, money: true },
    { name: 'Posted', key: Sort.Posted, num: postedNum, format: (f) => postedText(f * 1000, tz), money: true },
    { name: 'Miles', key: Sort.Miles, num: (r) => r.miles, format: (f) => fixed(f, 0) },
    { name: 'Dur', key: Sort.Duration, num: (r) => hours(r.duration), format: (f) => formatDuration(f * HOUR) },
    { name: 'Del', key: Sort.Deliveries, num: (r) => r.deliveries, format: count },
    { name: '$/mi', key: Sort.PerMile, num: perMile, format: money, money: true },
    { name: '$/del', key: Sort.PerDelivery, num: perDelivery, format: smallMoney, money: true },
  ];
}
