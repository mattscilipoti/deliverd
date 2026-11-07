// The ranked table, the typical-values row, the detail of the selected route and the alerts list,
// drawn as HTML from the app state. Pure: the same state gives the same page, and nothing here
// touches the document, so it can be tested in Node.

import { LEVEL_CLASS, alertName, alertSymbol, moneyCellLevel, rowAlerts, rowBadges, warnings } from '../core/alerts.js';
import { breakdown, BREAKDOWN_TITLE } from '../core/breakdown.js';
import { NO_KEY, NUM_SORT_KEYS, SORT_NAMES, sortArrow, tableColumns } from '../core/columns.js';
import { Fit, formatDuration, superscript, trim } from '../core/parse.js';
import { duplicateNumbers, routeSegments, ROUTE_MODES } from '../core/label.js';
import { filterActive, filterText, ranked, tiebreakAffected, topBy } from '../core/rank.js';
import { autoClosed, isClosed, many, travelMark } from '../core/route.js';
import { basisName } from '../core/settings.js';
import { displayPlace } from '../core/states.js';
import { NORM_LABELS, normText, statsOf } from '../core/stats.js';
import { formatWhen } from '../core/when.js';
import { esc } from './dom.js';

export const NORM_NAMES = ['median', 'middle half', 'mean', 'off'];

// Which columns each width of screen shows: all of them on a wide one, fewer on a phone.
const CLASS_OF = {
  'Net/hr': '', Pay: '', 'Rte/hr': 'wide', '$/hr': 'wide', 'Net Pay': 'wide', Posted: 'wide', Miles: 'mid', Dur: 'mid', Del: 'mid', '$/mi': 'wide', '$/del': 'wide',
};

const FIT_TEXT = { [Fit.Easy]: 'easy fit', [Fit.Tight]: 'tight fit', [Fit.No]: 'does not fit' };

// routeLabel is the Route column's text for route i: the places and vendor, shortened.
function routeLabel(S, i, dupNum) {
  const mode = ROUTE_MODES[S.routeMode];
  return routeSegments(S.routes[i], i + 1, mode, S.settings.homeState, dupNum)
    .map((seg) => (seg.dim ? `<span class="dim">${esc(seg.text)}</span>` : esc(seg.text)))
    .join('');
}

// routeName is a route's label as plain text, for messages.
export function routeName(S, r) {
  const i = S.routes.indexOf(r);
  return routeSegments(r, i < 0 ? S.routes.length + 1 : i + 1, ROUTE_MODES[S.routeMode], S.settings.homeState).map((x) => x.text).join('');
}

function badgeHtml(badges) {
  return badges.map((b) => (b.dim ? `<span class="dim">${esc(b.text)}</span>` : `<span class="al ${LEVEL_CLASS[b.level]}" title="${esc(alertName(b.kind))}">${esc(b.text)}</span>`)).join('');
}

function cellHtml(S, c, ci, r, i, ctx) {
  const v = c.num(r);
  let text = c.format(v);
  if (c.name === 'Posted' && !r.postedAt) text = '';
  const top = ctx.tops[ci]?.get(i);
  const mark = top ? `<sup>${superscript(top)}</sup>` : '';
  const cls = ['n', CLASS_OF[c.name]];
  if (c.small) cls.push('dim');
  if (c.name === 'Net/hr') {
    cls.push('hero');
    const lv = moneyCellLevel(ctx.rowKinds.get(ctx.pos + 1) ?? [], r, S.settings);
    if (lv !== null) cls.push(LEVEL_CLASS[lv]);
  } else if (isClosed(r)) {
    cls.push('dim');
  }
  if (c.name === 'Del' && many(r)) cls.push('review');
  if (c.name === 'Pay') text = `<span class="payblock">${esc(text)}</span>`;
  else text = esc(text);
  return `<td class="${cls.filter(Boolean).join(' ')}">${text}${mark}</td>`;
}

// facts lists what is known about a route, for its detail.
function facts(S, r) {
  const tz = S.settings.timezone;
  const f = [];
  const add = (k, v) => v !== '' && v !== undefined && f.push([k, v]);
  add('Carrier', r.carrier);
  add('Vendor', r.vendor);
  add('From', r.origin && displayPlace(r.origin));
  add('To', r.destination && displayPlace(r.destination));
  add('Fit', FIT_TEXT[r.fit]);
  add('Pickups', r.multiPickup ? 'multi-pickup' : '');
  add('Items', r.items);
  add('Heaviest', r.heaviestLb && `${trim(r.heaviestLb)} lb`);
  add('Total', r.totalLb && `${trim(r.totalLb)} lb`);
  add('Longest', r.maxDimIn && `${trim(r.maxDimIn)} in`);
  const tm = travelMark(r);
  add('Travel', (r.travelMiles || r.travelDuration) && `${tm ? `${tm} ` : ''}${trim(r.travelMiles ?? 0)} mi, ${formatDuration(r.travelDuration ?? 0)}`);
  add('Posted', r.postedAt && formatWhen(r.postedAt, 0, tz));
  if (isClosed(r)) add('Closed', autoClosed(r, tz) ? 'auto-closed at the end of the day' : formatWhen(r.closedAt, r.postedAt, tz));
  if (r.reopened) add('Reopened', 'yes');
  add('Entry №', r.entry);
  add('Imported from', r.source);
  return f;
}

function breakdownHtml(S, r) {
  const b = breakdown(r, S.settings);
  return `<div class="breakdown"><h4>${esc(BREAKDOWN_TITLE)}</h4><p>${esc(b.headline)}</p><table>${
    b.rows.map((x) => `<tr><th>${esc(x.label)}</th><td>${esc(x.working)}</td><td class="n">${esc(x.amount)}</td></tr>`).join('')
  }</table></div>`;
}

function detailHtml(S, r, i, pos, ws, ncols) {
  const lines = ws.filter((w) => w.ranks.includes(pos + 1) && w.ranks.length === 1);
  const dups = ws.filter((w) => w.ranks.length > 1 && w.ranks.includes(pos + 1));
  const act = (a, label, cls = '') => `<button type="button" data-act="${a}" class="${cls}">${label}</button>`;
  return `<tr class="detail"><td colspan="${ncols}"><div class="detail-box">
    <div class="actions">${act('edit', 'Edit')}${act('close', isClosed(r) ? 'Reopen' : 'Close…')}${act('delete', 'Delete', 'danger')}${act('breakdown', S.showBreakdown ? 'Hide working' : 'Show working')}</div>
    <dl>${facts(S, r).map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join('')}</dl>
    ${[...lines, ...dups].map((w) => alertLine(w)).join('')}
    ${S.showBreakdown ? breakdownHtml(S, r) : ''}
  </div></td></tr>`;
}

function alertLine(w) {
  const sym = badgeHtml([{ text: alertSymbol(w.kind), level: w.level, kind: w.kind }]);
  return `<p class="alert-line">${sym} ${esc(w.text)}</p>`;
}

// emptyText says why the table is empty, and what to do about it.
function emptyText(S) {
  if (!S.routes.length) return '<p class="empty">No routes yet. Enter one above, or use Import to add picr files.</p>';
  return `<p class="empty">None of the ${S.routes.length} routes match (${esc(filterText(S.filter))}). Choose other dates, or All dates.</p>`;
}

// view computes everything the page shows for the state.
export function view(S) {
  const s = S.settings;
  const order = ranked(S.routes, S.sort, S.filter, s);
  const ws = warnings(S.routes, order, s);
  const rowKinds = rowAlerts(ws);
  const cols = tableColumns(s);
  const stats = cols.map((c) => statsOf(order.map((i) => c.num(S.routes[i]))));
  const tops = cols.map((c) => (c.key < NUM_SORT_KEYS ? topBy(S.routes, c.key, S.filter, s) : null));
  const ties = tiebreakAffected(S.routes, order, S.sort, s);
  const dups = duplicateNumbers(S.routes, ROUTE_MODES[S.routeMode], s.homeState);
  const ncols = 5 + cols.length;

  const head = cols.map((c) => {
    const sortable = c.key !== NO_KEY;
    const arrow = S.sort === c.key ? ` <span class="arrow">${sortArrow(c.key)}</span>` : '';
    return `<th class="n ${CLASS_OF[c.name]} ${sortable ? 'sortable' : ''}" ${sortable ? `data-sort="${c.key}"` : ''}>${esc(c.name)}${arrow}</th>`;
  }).join('');

  let typical = '';
  if (S.normView !== 3 && order.length) {
    typical = `<tr class="typical"><td></td><td>${esc(NORM_LABELS[S.normView])}</td><td class="wide"></td><td class="wide"></td><td></td>${
      cols.map((c, ci) => `<td class="n ${CLASS_OF[c.name]}">${esc(normText(S.normView, stats[ci], c.format, 14))}</td>`).join('')}</tr>`;
  }

  const rows = order.map((i, pos) => {
    const r = S.routes[i];
    const badges = rowBadges(r, rowKinds.get(pos + 1) ?? [], s);
    const selected = r.id === S.sel;
    const ctx = { tops, rowKinds, pos };
    const cls = [selected ? 'sel' : '', isClosed(r) ? 'closed' : '', r.fit === Fit.No ? 'nofit' : ''].filter(Boolean).join(' ');
    const main = `<tr class="route ${cls}" data-id="${esc(r.id)}">
      <td class="rank">${pos + 1}${ties.has(i) ? '*' : ''}</td>
      <td class="label">${routeLabel(S, i, dups[i])}</td>
      <td class="n wide entry dim">${r.entry ?? ''}</td>
      <td class="pickup wide">${r.multiPickup ? '⇶' : ''}</td>
      <td class="alerts">${badgeHtml(badges)}</td>
      ${cols.map((c, ci) => cellHtml(S, c, ci, r, i, ctx)).join('')}</tr>`;
    return selected ? main + detailHtml(S, r, i, pos, ws, ncols) : main;
  }).join('');

  const table = order.length ? `<table class="routes">
    <thead><tr><th>#</th><th>Route</th><th class="n wide entry">№</th><th class="wide">⇶</th><th>⚠</th>${head}</tr></thead>
    <tbody>${typical}${rows}</tbody></table>` : emptyText(S);

  const total = `${S.routes.length} route${S.routes.length === 1 ? '' : 's'}`;
  const noPosted = S.filter.postedFrom || S.filter.postedTo ? S.routes.filter((r) => !r.postedAt).length : 0;
  const title = filterActive(S.filter)
    ? `${esc(filterText(S.filter))}: ${order.length} of ${total}${noPosted ? `, ${noPosted} with no posted time hidden` : ''}`
    : total;

  const alerts = ws.length
    ? `<details class="alert-list" ${S.alertsOpen ? 'open' : ''}><summary>Alerts (${ws.length})</summary>${ws.map((w) => alertLine(w)).join('')}</details>`
    : '';

  return { order, ws, table, title, alerts, sortName: SORT_NAMES[S.sort], basis: basisName(s.basis) };
}
