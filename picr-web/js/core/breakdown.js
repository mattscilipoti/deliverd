// The net-pay breakdown: the working for one route, line by line, on the chosen cost basis.
// Ported from picr's breakdown.go. It returns data so the page can lay it out as a table.

import { fixed, formatDuration, money } from './parse.js';
import { autoClosed, hours, isClosed, perHour, totalDuration, totalMiles, travelMark, TRAVEL_TO_VENDOR } from './route.js';
import { Basis, cost, gasCost, irsCost, net, netPerHour } from './settings.js';
import { formatWhen } from './when.js';

export const BREAKDOWN_TITLE = 'How the net pay is worked out';

// breakdown shows how a route's pay becomes its net pay and net per hour: the miles and time with
// the travel added, what each mile costs on the chosen basis, and the two divisions. headline is
// the first line; rows are {label, working, amount}.
export function breakdown(r, s) {
  const tz = s.timezone;
  const total = totalMiles(r);
  const row = (label, working, amount = '') => ({ label, working, amount });
  const loss = (f) => `-${money(f)}`;
  const miles1 = (f) => fixed((f ?? 0), 1);

  let headline = `From ${money(perHour(r))}/hr paid to ${money(netPerHour(s, r))}/hr net`;
  if (r.postedAt) headline += `  ·  posted ${formatWhen(r.postedAt, 0, tz)}`;
  if (autoClosed(r, tz)) headline += '  ·  auto-closed at the end of the day';
  else if (isClosed(r)) headline += `  ·  closed ${formatWhen(r.closedAt, r.postedAt, tz)}`;

  const rows = [
    row('Pay', `${money(r.pay)} for ${formatDuration(r.duration)}`, money(r.pay)),
    row('Driven', `${miles1(r.miles)} mi route + ${miles1(r.travelMiles)} mi travel = ${miles1(total)} mi`),
    row('Duration', `${formatDuration(r.duration)} route + ${formatDuration(r.travelDuration ?? 0)} travel = ${formatDuration(totalDuration(r))}`),
  ];
  const tm = travelMark(r);
  if (tm) { // looked up: say to what, and from where
    let where = `${r.origin ?? ''} (the city)`;
    if (r.travelTo === TRAVEL_TO_VENDOR) {
      where = r.vendor ?? '';
      if (r.travelAddress) where += `, ${r.travelAddress}`;
    }
    if (r.travelFrom) where += ` from ${r.travelFrom}`;
    rows.push(row('Travel to', `${tm} ${where}`));
  }
  if (s.basis === Basis.IRS) {
    rows.push(row('IRS rate', `${miles1(total)} mi × $${fixed(s.irsPerMile, 3)}/mi`, loss(irsCost(s, total))));
    rows.push(row('', '(fuel and wear are inside the IRS rate)'));
  } else if (s.basis === Basis.Gas) {
    rows.push(row('Gas', `${miles1(total)} mi ÷ ${s.mpg} mpg × $${fixed(s.gasPerGal, 4)}/gal`, loss(gasCost(s, total))));
    rows.push(row('', '(wear is not counted on this basis)'));
  } else {
    rows.push(row('Gas', `${miles1(total)} mi ÷ ${s.mpg} mpg × $${fixed(s.gasPerGal, 4)}/gal`, loss(gasCost(s, total))));
    rows.push(row('Wear', `${miles1(total)} mi × $${fixed(s.wearPerMile, 3)}/mi`, loss(total * s.wearPerMile)));
  }
  rows.push(row('Net pay', `${money(r.pay)} - ${money(cost(s, total))}`, money(net(s, r))));
  rows.push(row('Net/hr', `${money(net(s, r))} ÷ ${formatDuration(totalDuration(r))} (${fixed(hours(totalDuration(r)), 2)} h)`, money(netPerHour(s, r))));
  return { headline, rows };
}
