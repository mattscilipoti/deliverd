// The dialogs: a question, a one-line prompt, the sets, the costs and the help. Each is its own
// <dialog> element, made when it opens and removed when it closes, so one can open another.

import { Basis, basisName, costNotes, markSetByHand, validateSettings } from '../core/settings.js';
import { normalizeState } from '../core/states.js';
import { $, esc } from './dom.js';

function modal(html, cls = '') {
  const dlg = document.createElement('dialog');
  dlg.className = cls;
  dlg.innerHTML = html;
  document.body.append(dlg);
  // Cancel is not a submit button: Enter in a field submits with the form's first submit button,
  // which must be the OK one.
  dlg.addEventListener('click', (e) => { if (e.target.closest('[data-cancel]')) dlg.close('cancel'); });
  const done = new Promise((resolve) => dlg.addEventListener('close', () => {
    dlg.remove();
    resolve(dlg.returnValue);
  }));
  dlg.showModal();
  return { dlg, done };
}

export const dialogOpen = () => !!document.querySelector('dialog[open]');

// ask is a yes/no question; it resolves true for yes.
export async function ask({ title, text = '', ok = 'OK', danger = false }) {
  const { done } = modal(`<form method="dialog"><h2>${esc(title)}</h2>${text ? `<p>${esc(text)}</p>` : ''}
    <menu><button type="button" data-cancel>Cancel</button><button value="ok" class="${danger ? 'danger' : 'primary'}" autofocus>${esc(ok)}</button></menu></form>`);
  return (await done) === 'ok';
}

// prompt asks for a line of text; it resolves to the text, or null if cancelled. validate returns
// an error message to keep the dialog open, or '' to accept.
export async function prompt({ title, label = '', value = '', placeholder = '', ok = 'OK', validate = () => '', note = '' }) {
  const { dlg, done } = modal(`<form method="dialog"><h2>${esc(title)}</h2>
    <label>${esc(label)}<input name="v" type="text" value="${esc(value)}" placeholder="${esc(placeholder)}" autocomplete="off" spellcheck="false" autofocus></label>
    ${note ? `<p class="dim">${esc(note)}</p>` : ''}<p class="error"></p>
    <menu><button type="button" data-cancel>Cancel</button><button value="ok" class="primary">${esc(ok)}</button></menu></form>`);
  const input = $('input', dlg);
  input.select();
  $('form', dlg).addEventListener('submit', (e) => {
    if (e.submitter?.value !== 'ok') return;
    const err = validate(input.value);
    if (err) {
      e.preventDefault();
      $('.error', dlg).textContent = err;
    }
  });
  return (await done) === 'ok' ? input.value : null;
}

const COST_FIELDS = [
  { key: 'mpg', label: 'Vehicle mpg', mode: 'decimal' },
  { key: 'gasPerGal', label: 'Gas $/gal', mode: 'decimal' },
  { key: 'irsPerMile', label: 'IRS $/mile', mode: 'decimal' },
  { key: 'wearPerMile', label: 'Wear $/mile', mode: 'decimal' },
];

// costsDialog edits the vehicle and cost numbers, each with the line saying where its source's
// number came from and how far yours is from it.
export async function costsDialog(app) {
  const s = app.S.settings;
  const zones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  const { dlg, done } = modal(`<form method="dialog" class="costs"><h2>Costs</h2>
    <p class="dim">Net pay subtracts the cost of driving each route's miles (and the travel to it). <b>Estimate</b> is gas plus wear; the <b>IRS rate</b> already includes fuel; <b>gas only</b> is a floor.</p>
    ${COST_FIELDS.map((f) => `<div class="cost"><label>${esc(f.label)}<input name="${f.key}" type="text" inputmode="${f.mode}" value="${esc(s[f.key])}"></label><p class="note dim" data-note="${f.key}"></p></div>`).join('')}
    <div class="cost"><label>Net pay basis<select name="basis">${[Basis.Estimate, Basis.IRS, Basis.Gas].map((b) => `<option value="${b}" ${s.basis === b ? 'selected' : ''}>${esc(basisName(b))}</option>`).join('')}</select></label></div>
    <div class="cost"><label>Home state<input name="homeState" type="text" value="${esc(s.homeState)}" size="14"></label><p class="note dim">fills in bare places, short labels</p></div>
    <div class="cost"><label>Home city<input name="homeCity" type="text" value="${esc(s.homeCity)}" placeholder="city, state (optional)"></label><p class="note dim">where travel starts (travel lookups are not in this version yet)</p></div>
    <div class="cost"><label>Home ZIP<input name="homeZip" type="text" inputmode="numeric" maxlength="5" value="${esc(s.homeZip)}" placeholder="optional"></label></div>
    <div class="cost"><label>Time zone<input name="timezone" type="text" list="zones" value="${esc(s.timezone)}"></label><p class="note dim">times are shown in it, and a day ends in it</p>
      <datalist id="zones">${zones.map((z) => `<option value="${esc(z)}">`).join('')}</datalist></div>
    <p class="error"></p>
    <menu><button type="button" data-cancel>Cancel</button><button value="ok" class="primary">Save</button></menu></form>`, 'wide');
  let result = null;
  const form = $('form', dlg);
  const typed = () => Object.fromEntries(COST_FIELDS.map((f) => [f.key, form.elements[f.key].value]));
  const notes = () => {
    const n = costNotes(s, typed(), Date.now());
    for (const f of COST_FIELDS) {
      const el = $(`[data-note=${f.key}]`, form);
      el.textContent = n[f.key].text;
      el.classList.toggle('review', n[f.key].differs); // yellow when yours differs from the source's
    }
  };
  form.addEventListener('input', notes);
  notes();
  form.addEventListener('submit', (e) => {
    if (e.submitter?.value !== 'ok') return;
    const fail = (msg) => {
      e.preventDefault();
      $('.error', dlg).textContent = msg;
    };
    const next = { ...s, basis: Number(form.elements.basis.value) };
    for (const f of COST_FIELDS) {
      const n = Number(form.elements[f.key].value);
      if (form.elements[f.key].value.trim() === '' || Number.isNaN(n)) return fail(`${f.label} must be a number`);
      next[f.key] = n;
    }
    const state = form.elements.homeState.value.trim();
    next.homeState = state === '' ? '' : normalizeState(state) ?? state;
    next.homeCity = form.elements.homeCity.value.trim();
    next.homeZip = form.elements.homeZip.value.trim();
    next.timezone = form.elements.timezone.value.trim();
    try {
      validateSettings(next);
    } catch (err) {
      return fail(err.message);
    }
    markSetByHand(s, next, Date.now());
    next.updatedAt = Date.now();
    result = next;
    return undefined;
  });
  if ((await done) === 'ok' && result) await app.saveSettings(result);
}

export function helpDialog() {
  const k = (keys, what) => `<tr><th>${keys}</th><td>${what}</td></tr>`;
  modal(`<div class="help"><h2>Help</h2>
    <h3>Entering a route</h3>
    <p>When you leave a field, what you typed becomes what it was read as: <code>5 39</code> is <code>5h:39m</code>, <code>$45.50</code> is <code>45.5</code>, <code>e</code> is <code>easy</code>, <code>3pm</code> is the full date, time and zone, <code>Bowie</code> is <code>Bowie, MD</code>. A field that doesn't read is left as typed, with the reason under the form.</p>
    <ul><li>Pay: <code>45</code>, <code>$45.50</code></li><li>Duration: <code>1h:30m</code>, <code>1h30m</code>, <code>1:30</code>, <code>5 39</code>, <code>90m</code>, <code>45</code> (minutes)</li>
    <li>Posted, Closed: <code>3:45pm</code>, <code>15:45</code>, <code>11/2 3pm</code>, <code>2026-11-02 15:45</code>; a time alone is on the posted date</li>
    <li>Fit: <code>easy</code>, <code>tight</code>, <code>no</code> (or e, t, n) &nbsp; Multi-pickup: <code>y</code> or <code>n</code></li></ul>
    <p>A gray suggestion after what you type comes from your saved sets, most used first: <kbd>Tab</kbd> or tap <b>⇥</b> takes it. Enter moves on, and adds the route once you are past Deliveries.</p>
    <h3>Keys</h3><p class="dim">With a keyboard, when you are not typing in a field. <kbd>Esc</kbd> leaves the form.</p>
    <table class="keys">
      ${k('<kbd>↑</kbd> <kbd>↓</kbd> <kbd>k</kbd> <kbd>j</kbd>', 'select a route')}
      ${k('<kbd>e</kbd> <kbd>d</kbd>', 'edit, delete the selected route')}
      ${k('<kbd>u</kbd>', 'close the selected route (asks when), or reopen it')}
      ${k('<kbd>s</kbd> <kbd>S</kbd>', 'step forward, back through what routes are ranked by')}
      ${k('<kbd>f</kbd> <kbd>D</kbd>', 'filter by duration; show only possible duplicates')}
      ${k('<kbd>n</kbd>', 'typical row: median, middle half, mean, off')}
      ${k('<kbd>x</kbd>', 'net basis: estimate, IRS rate, gas only')}
      ${k('<kbd>b</kbd> <kbd>r</kbd>', 'show the net-pay working; switch the Route layout')}
      ${k('<kbd>g</kbd>', 'costs')}
      ${k('<kbd>o</kbd> <kbd>w</kbd>', 'import picr files; export all routes as one picr file')}
      ${k('<kbd>a</kbd> <kbd>i</kbd> <kbd>Enter</kbd>', 'back to the form')}
      ${k('<kbd>Ctrl</kbd>+<kbd>X</kbd>', 'in the form: close the route now and add it')}
      ${k('<kbd>?</kbd>', 'this help')}
    </table>
    <h3>Dates</h3><p>The table shows the routes posted <b>today</b> (in your time zone setting). Under the table's controls, <b>Posted</b> picks a range of dates or all dates; routes with no posted time show only under All dates.</p>
    <h3>Saving and importing</h3><p>Everything is kept in this browser as you go; there is no Save, and all routes are together, not in sets. <b>Import</b> (or drop files on the page) adds the routes in picr's files, skipping any already here; <b>Export</b> writes every route as one picr file.</p>
    <menu><button value="ok" class="primary" formmethod="dialog" onclick="this.closest('dialog').close()">Close</button></menu></div>`, 'wide');
}
