// The app: holds the state (all the routes, the sort, the filters, the selection), turns clicks
// and keys into changes, writes every change to the repository at once, and redraws.

import { FIELDS } from '../core/fields.js';
import { formFromRoute, routeFromForm } from '../core/formnorm.js';
import { DEFAULT_SORT, filterText, ranked } from '../core/rank.js';
import { NUM_SORT_KEYS, SORT_NAMES } from '../core/columns.js';
import { formatDuration, parseDuration } from '../core/parse.js';
import { autoClose, isClosed, nextEntry } from '../core/route.js';
import { basisName, nextBasis, staleWarning } from '../core/settings.js';
import { carriersOf, latestCarrier, placesOf, vendorsOf } from '../core/suggest.js';
import { parseSet, serializeSet } from '../core/picrjson.js';
import { postedBounds, rangeError, todayRange, todayText } from '../core/range.js';
import { formatWhen, parseWhen, whenInput } from '../core/when.js';
import { clock12, parts, ymd } from '../core/zone.js';
import { ROUTE_MODES } from '../core/label.js';
import { $, esc } from './dom.js';
import { ask, costsDialog, dialogOpen, helpDialog, prompt } from './dialogs.js';
import { createForm } from './form.js';
import { installKeys } from './keys.js';
import { NORM_NAMES, routeName, view } from './view.js';

const FORM_KEYS = new Set(FIELDS.map((f) => f.key));

export async function startApp({ repo }) {
  const S = {
    repo,
    settings: await repo.loadSettings(),
    routes: [],
    sort: DEFAULT_SORT,
    range: todayRange(), // routes posted today, until you pick other dates
    limits: { maxDuration: 0, duplicatesOnly: false },
    filter: null, // limits and range together, worked out on each draw
    normView: 0,
    routeMode: 0,
    showBreakdown: false,
    alertsOpen: true,
    sel: null,
    editingId: null,
    carry: {},
    status: '',
  };
  const now = () => Date.now();
  const tz = () => S.settings.timezone;

  // --- prefs: the sort, typical row and layout are remembered on this device (not synced) ---
  const prefs = (await repo.getMeta('prefs')) ?? {};
  Object.assign(S, Object.fromEntries(['sort', 'normView', 'routeMode', 'showBreakdown'].filter((k) => prefs[k] !== undefined).map((k) => [k, prefs[k]])));
  const savePrefs = () => repo.setMeta('prefs', { sort: S.sort, normView: S.normView, routeMode: S.routeMode, showBreakdown: S.showBreakdown });

  // fullFilter is what is shown: the duration and duplicate limits, and the posted range with
  // today worked out now.
  function fullFilter() {
    const b = postedBounds(S.range, tz(), now());
    return { ...S.limits, postedFrom: b.from, postedTo: b.to, postedText: b.text };
  }

  // --- drawing ---
  let form;

  // On a phone the form folds away behind a button so the ranking is what you see first.
  const phone = () => matchMedia('(max-width: 719px)').matches;
  function showForm(open) {
    $('#form-root').classList.toggle('collapsed', !open);
    $('#toggle-form').setAttribute('aria-expanded', String(open));
    $('#toggle-form').textContent = open ? '▲ Hide the form' : '+ Add a route';
  }

  let drawnDay = '';
  function render() {
    S.filter = fullFilter();
    drawnDay = todayText(tz(), now());
    const v = view(S);
    $('#table-title').innerHTML = `Routes (${v.title}): ranked by ${esc(v.sortName)}`;
    $('#table-root').innerHTML = v.table;
    $('#alerts-root').innerHTML = v.alerts;
    $('#sort').value = String(S.sort);
    $('#norm').value = String(S.normView);
    $('#basis').textContent = basisName(S.settings.basis);
    $('#layout').textContent = ROUTE_MODES[S.routeMode].name;
    $('#dups').checked = S.limits.duplicatesOnly;
    $('#maxdur').value = S.limits.maxDuration ? formatDuration(S.limits.maxDuration) : '';
    $('#range').value = S.range.mode;
    $('#range-dates').hidden = S.range.mode !== 'range';
    if (document.activeElement !== $('#from')) $('#from').value = S.range.from;
    if (document.activeElement !== $('#to')) $('#to').value = S.range.to;
    $('#range-error').textContent = rangeError(S.range);
    $('#range-today').textContent = S.range.mode === 'today' ? drawnDay : '';
    const stale = staleWarning(S.settings, now());
    $('#status').innerHTML = [stale && `<span class="review">${esc(stale)}</span>`, S.status && esc(S.status)].filter(Boolean).join(' · ');
  }

  const say = (msg) => { S.status = msg; render(); };
  const fail = (e) => say(e.message ?? String(e));
  const guard = (fn) => async (...a) => {
    try {
      return await fn(...a);
    } catch (e) {
      fail(e);
      return undefined;
    }
  };

  function refreshSuggestions() {
    form.setSuggestions({ carriers: carriersOf(S.routes), vendors: vendorsOf(S.routes), places: placesOf(S.routes) });
  }

  // --- the routes ---
  const byId = (id) => S.routes.find((r) => r.id === id);

  async function persist(r) {
    const saved = await repo.saveRoute(r);
    const i = S.routes.findIndex((x) => x.id === saved.id);
    if (i >= 0) S.routes[i] = saved;
    else S.routes.push(saved);
    return saved;
  }

  // autoCloseAll closes, at the end of the day each was posted, every open route whose day is over.
  async function autoCloseAll() {
    let n = 0;
    for (const r of S.routes) {
      if (autoClose(r, now(), tz())) {
        n++;
        await repo.saveRoute(r);
      }
    }
    return n;
  }

  // --- importing and exporting picr's files ---
  const baseName = (f) => f.name.replace(/\.json$/i, '');

  // importFiles reads picr set files and adds their routes to the pool, skipping any already here.
  async function importFiles(files) {
    const lines = [];
    const added = [];
    let skipped = 0;
    for (const f of files) {
      try {
        const set = parseSet(await f.text(), baseName(f));
        const r = await repo.importRoutes(set.routes, baseName(f));
        added.push(...r.added);
        skipped += r.skipped;
        lines.push(`${baseName(f)}: ${r.added.length} added${r.skipped ? `, ${r.skipped} already here` : ''}`);
      } catch (e) {
        lines.push(`${f.name}: ${e.message}`);
      }
    }
    S.routes = await repo.loadRoutes();
    await autoCloseAll();
    refreshSuggestions();
    let tail = '';
    // Routes with no posted time, or posted on other days, would not show: say so rather than look empty.
    const visible = new Set(ranked(S.routes, S.sort, fullFilter(), S.settings).map((i) => S.routes[i].id));
    if (added.length && !added.some((r) => visible.has(r.id))) {
      S.range = { mode: 'all', from: '', to: '' };
      tail = ` Showing all dates, since none of them match "${filterText(fullFilter())}".`;
    }
    say(`Imported ${lines.join('; ')}.${tail}`);
  }

  function pickFiles() {
    const input = $('#import-file');
    input.value = '';
    input.click();
  }

  function download(name, text) {
    const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }));
    const a = Object.assign(document.createElement('a'), { href: url, download: `${name}.json` });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  // exportAll writes every route (not just the ones shown) as one picr file.
  function exportAll() {
    if (!S.routes.length) return say('Nothing to export yet.');
    const name = `picr-web-${todayText(tz(), now())}`;
    download(name, serializeSet(name, S.routes));
    say(`Exported ${S.routes.length} routes as ${name}.json: picr opens it from its sets folder.`);
  }

  // --- adding, editing and closing routes ---
  async function submit() {
    if (!form.leaveAll()) return;
    let r;
    try {
      r = routeFromForm(form.values(), { settings: S.settings, now: now() });
    } catch (e) {
      form.error(e.message);
      return;
    }
    const editing = S.editingId ? byId(S.editingId) : null;
    if (editing) {
      const kept = Object.fromEntries(Object.entries(editing).filter(([k]) => !FORM_KEYS.has(k)));
      r = { ...kept, ...r };
      if (editing.closedAt && !r.closedAt) r.reopened = true; // clearing Closed reopens it for good
    } else {
      r.entry = nextEntry(S.routes);
    }
    autoClose(r, now(), tz());
    const saved = await persist(r);
    S.sel = saved.id;
    S.editingId = null;
    if (!editing) S.carry = { carrier: saved.carrier, origin: saved.origin, vendor: saved.vendor };
    S.status = `${editing ? 'Saved' : 'Added'} ${routeName(S, saved)}, $${saved.pay.toFixed(2)}, ${saved.miles} mi, ${formatDuration(saved.duration)}`;
    // A route posted on another day would vanish into the date filter: say so.
    S.filter = fullFilter();
    if (!ranked(S.routes, S.sort, S.filter, S.settings).some((i) => S.routes[i].id === saved.id)) {
      S.status += ' (not shown: it was not posted in the dates selected)';
    }
    form.blank(S.carry);
    refreshSuggestions();
    render();
    if (matchMedia('(pointer: fine)').matches) form.focus('pay');
  }

  // closeNow is Ctrl+X: in the form, fill Closed with now and add or update the route; otherwise
  // close the selected route now.
  async function closeNow() {
    const v = form.values();
    if (form.editing || v.pay.trim() !== '' || v.miles.trim() !== '') {
      const el = $('[name=closedAt]');
      const before = el.value;
      el.value = whenInput(now(), tz());
      await submit();
      if (S.editingId || form.values().closedAt) el.value = before; // it did not go through: put Closed back
      return;
    }
    const r = byId(S.sel);
    if (!r) return say('Select a route to close.');
    if (!isClosed(r)) {
      await persist({ ...r, closedAt: now() });
      say(`Closed ${routeName(S, r)}`);
    }
    return undefined;
  }

  async function toggleClosed(id) {
    const r = byId(id);
    if (!r) return;
    if (isClosed(r)) {
      const { closedAt, ...rest } = r;
      await persist({ ...rest, reopened: true }); // reopened: the day ending does not close it again
      say('Reopened');
      return;
    }
    const base = r.postedAt || now();
    const p = parts(now(), tz());
    const onPostedDay = !r.postedAt || ymd(parts(r.postedAt, tz())) === ymd(p);
    const value = onPostedDay ? clock12(p) : `${ymd(p)} ${clock12(p)}`; // posted on another day: say which
    let at;
    const text = await prompt({
      title: 'Closed at', label: 'When did it go?', value, ok: 'Close', placeholder: '3:45pm, 15:45, 11/2 3:45pm',
      note: 'Enter keeps now. A time alone is on the date it was posted.',
      validate: (t) => {
        try {
          at = t.trim() === '' ? now() : parseWhen(t, base, tz());
          if (r.postedAt && at < r.postedAt - (r.postedAt % 60000)) return `${formatWhen(at, r.postedAt, tz())} is before the route was posted (${formatWhen(r.postedAt, at, tz())})`;
          return '';
        } catch (e) {
          return e.message;
        }
      },
    });
    if (text === null) return;
    await persist({ ...r, closedAt: at });
    say(`Marked closed at ${formatWhen(at, r.postedAt, tz())}`);
  }

  async function removeRoute(id) {
    const r = byId(id);
    if (!r) return;
    if (!(await ask({ title: `Delete ${routeName(S, r)}?`, text: `$${r.pay.toFixed(2)}, ${r.miles} mi`, ok: 'Delete', danger: true }))) return;
    await repo.removeRoute(id);
    S.routes = S.routes.filter((x) => x.id !== id);
    if (S.sel === id) S.sel = null;
    if (S.editingId === id) cancelEdit();
    say(`Deleted ${routeName(S, r)}`);
  }

  function editRoute(id) {
    const r = byId(id);
    if (!r) return;
    S.editingId = id;
    showForm(true);
    form.edit(formFromRoute(r, { settings: S.settings }), `${routeName(S, r)} (№ ${r.entry})`);
    $('#form-root').scrollIntoView({ block: 'nearest' });
    form.focus('pay');
  }

  function cancelEdit() {
    S.editingId = null;
    form.blank(S.carry);
    render();
  }

  // --- choosing what to show ---
  const setSort = (k) => { S.sort = ((k % NUM_SORT_KEYS) + NUM_SORT_KEYS) % NUM_SORT_KEYS; savePrefs(); render(); };
  const stepSort = (d) => setSort(S.sort + d);
  const setNorm = (v) => { S.normView = v % NORM_NAMES.length; savePrefs(); render(); };
  const toggleDuplicates = () => { S.limits = { ...S.limits, duplicatesOnly: !S.limits.duplicatesOnly }; render(); };
  const toggleLayout = () => { S.routeMode = (S.routeMode + 1) % ROUTE_MODES.length; savePrefs(); render(); };
  const toggleBreakdown = () => { S.showBreakdown = !S.showBreakdown; savePrefs(); render(); };
  const select = (id) => { S.sel = id; render(); };

  // setRange changes which posted dates are shown: today, a range of dates, or all.
  function setRange(range) {
    S.range = range;
    render();
  }
  const setRangeMode = (mode) => setRange({ ...S.range, mode });

  function setMaxDuration(text) {
    if (text.trim() === '') {
      S.limits = { ...S.limits, maxDuration: 0 };
    } else {
      try {
        S.limits = { ...S.limits, maxDuration: parseDuration(text) };
      } catch (e) {
        return say(e.message);
      }
    }
    return render();
  }

  async function askMaxDuration() {
    const t = await prompt({ title: 'Show routes shorter than', value: S.limits.maxDuration ? formatDuration(S.limits.maxDuration) : '', placeholder: '1h:30m, 5 39 or 90m (blank clears)', ok: 'Filter' });
    if (t !== null) setMaxDuration(t);
  }

  function moveSel(d) {
    S.filter = fullFilter();
    const order = ranked(S.routes, S.sort, S.filter, S.settings);
    if (!order.length) return;
    const pos = order.findIndex((i) => S.routes[i].id === S.sel);
    const next = pos < 0 ? (d > 0 ? 0 : order.length - 1) : Math.min(order.length - 1, Math.max(0, pos + d));
    S.sel = S.routes[order[next]].id;
    render();
    $('tr.route.sel')?.scrollIntoView({ block: 'nearest' });
  }

  async function saveSettings(next) {
    await repo.saveSettings(next);
    S.settings = next;
    say('Costs saved');
  }

  async function cycleBasis() {
    await saveSettings({ ...S.settings, basis: nextBasis(S.settings.basis) });
    say(`Net pay basis: ${basisName(S.settings.basis)}`);
  }

  // The page's own actions, for the form, the dialogs and the keys.
  const app = {
    S,
    repo,
    settings: () => S.settings,
    now,
    submit: guard(submit),
    closeNow: guard(closeNow),
    cancelEdit,
    command() { if (!S.sel) moveSel(1); else render(); },
    help: helpDialog,
    importFiles: guard(importFiles),
    pickFiles,
    exportAll,
    saveSettings: guard(saveSettings),
    editRoute, toggleClosed: guard(toggleClosed), removeRoute: guard(removeRoute),
    setSort, stepSort, setNorm, toggleDuplicates, toggleLayout, toggleBreakdown, select, moveSel, askMaxDuration,
    cycleBasis: guard(cycleBasis),
    costs: () => costsDialog(app),
    focusForm: () => form.focus('pay'),
    dialogOpen,
    render,
  };

  // --- start up ---
  form = createForm($('#form-root'), app);
  app.form = form;
  S.routes = await repo.loadRoutes();
  await autoCloseAll();
  S.carry = { carrier: latestCarrier(S.routes) };
  refreshSuggestions();
  form.blank(S.carry);
  showForm(!phone() || S.routes.length === 0);
  if (matchMedia('(pointer: fine)').matches) form.focus('pay');
  $('#toggle-form').addEventListener('click', () => {
    const open = $('#form-root').classList.contains('collapsed');
    showForm(open);
    if (open) form.focus('pay');
  });

  // --- the page's controls ---
  $('#sort').innerHTML = SORT_NAMES.map((n, i) => `<option value="${i}">${esc(n)}</option>`).join('');
  $('#norm').innerHTML = NORM_NAMES.map((n, i) => `<option value="${i}">${esc(n)}</option>`).join('');
  $('#sort').addEventListener('change', (e) => setSort(Number(e.target.value)));
  $('#norm').addEventListener('change', (e) => setNorm(Number(e.target.value)));
  $('#range').addEventListener('change', (e) => setRangeMode(e.target.value));
  $('#from').addEventListener('change', (e) => setRange({ ...S.range, from: e.target.value }));
  $('#to').addEventListener('change', (e) => setRange({ ...S.range, to: e.target.value }));
  $('#dups').addEventListener('change', toggleDuplicates);
  $('#maxdur').addEventListener('change', (e) => setMaxDuration(e.target.value));
  $('#basis').addEventListener('click', app.cycleBasis);
  $('#layout').addEventListener('click', toggleLayout);
  $('#btn-import').addEventListener('click', pickFiles);
  $('#btn-export').addEventListener('click', exportAll);
  $('#btn-costs').addEventListener('click', app.costs);
  $('#btn-help').addEventListener('click', app.help);
  $('#import-file').addEventListener('change', (e) => {
    const files = [...e.target.files];
    e.target.value = ''; // so choosing the same file again is a change
    app.importFiles(files);
  });
  // Files dropped anywhere on the page are imported too.
  document.addEventListener('dragover', (e) => { if ([...(e.dataTransfer?.types ?? [])].includes('Files')) e.preventDefault(); });
  document.addEventListener('drop', (e) => {
    if (!e.dataTransfer?.files?.length) return;
    e.preventDefault();
    app.importFiles([...e.dataTransfer.files]);
  });
  $('#alerts-root').addEventListener('toggle', (e) => { S.alertsOpen = e.target.open; }, true);
  $('#table-root').addEventListener('click', (e) => {
    const th = e.target.closest('th[data-sort]');
    if (th) return setSort(Number(th.dataset.sort));
    const act = e.target.closest('[data-act]');
    const row = e.target.closest('tr.route, tr.detail');
    const id = row?.dataset.id ?? $('tr.route.sel')?.dataset.id;
    if (act) {
      return { edit: () => editRoute(S.sel), close: () => app.toggleClosed(S.sel), delete: () => app.removeRoute(S.sel), breakdown: toggleBreakdown }[act.dataset.act]();
    }
    if (e.target.closest('tr.route')) return select(id === S.sel ? null : id);
    return undefined;
  });

  installKeys(app);
  // Once a minute: close the routes whose day is over, and move "today" on at midnight.
  setInterval(async () => {
    if ((await autoCloseAll()) || todayText(tz(), now()) !== drawnDay) render();
  }, 60000);
  render();
  return app;
}
