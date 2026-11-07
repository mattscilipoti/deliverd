// The route form: picr's fields in its order, normalised as you leave each one, with a gray
// suggestion after what you type (Tab or a tap takes it). The form is built once and kept, so
// typing is never interrupted by the page redrawing around it.

import { DEFAULT_FIT, FIELDS, FIT_SUGGESTIONS } from '../core/fields.js';
import { normalizeField } from '../core/formnorm.js';
import { suggestion } from '../core/suggest.js';
import { whenInput } from '../core/when.js';
import { $, $$, esc } from './dom.js';

// Fields the phone hides behind "More fields"; a wide screen always shows them.
const MORE = new Set(['closedAt', 'items', 'heaviestLb', 'totalLb', 'maxDimIn', 'travelMiles', 'travelDuration']);
const ENTER_SUBMITS_FROM = FIELDS.findIndex((f) => f.key === 'deliveries'); // Enter adds the route once past Deliveries

// createForm builds the form into root. app supplies what the form needs from the page:
// settings(), now(), values for suggestions, and the actions submit, closeNow, cancel, command, help.
export function createForm(root, app) {
  root.innerHTML = `
    <form id="route-form" autocomplete="off" novalidate>
      <p class="editing" hidden></p>
      <div class="fields">${FIELDS.map((f) => `
        <div class="fld ${MORE.has(f.key) ? 'more' : ''}" data-key="${f.key}">
          <label for="f-${f.key}">${esc(f.label)}${f.required ? '<span class="req" title="required">˚</span>' : ''}</label>
          <div class="box">
            <span class="ghost" aria-hidden="true"></span>
            <input id="f-${f.key}" name="${f.key}" type="text" ${f.mode ? `inputmode="${f.mode}"` : ''} enterkeyhint="next"
              placeholder="${esc(f.hint)}" autocapitalize="${f.suggest ? 'words' : 'none'}" spellcheck="false">
            <button type="button" class="take" tabindex="-1" hidden aria-label="Take the suggestion">⇥</button>
          </div>
        </div>`).join('')}
      </div>
      <p class="error" role="alert"></p>
      <p class="legend dim"><span class="req">˚</span> required: pay, miles, time and deliveries</p>
      <div class="buttons">
        <button type="submit" class="primary" data-role="add">Add route</button>
        <button type="button" data-role="close-save" title="Ctrl+X: fill Closed with now, add the route">Close now &amp; add</button>
        <button type="button" data-role="cancel" hidden>Cancel edit</button>
        <button type="button" data-role="more" class="more-toggle">More fields</button>
      </div>
    </form>`;

  const form = $('#route-form', root);
  const input = (key) => $(`[name="${key}"]`, form);
  const state = { editing: false, prefilled: new Set(), sugg: { carriers: [], vendors: [], places: [] } };

  const values = () => Object.fromEntries(FIELDS.map((f) => [f.key, input(f.key).value]));
  const ctx = () => ({ settings: app.settings(), now: app.now(), values: values() });

  const showError = (msg) => { $('.error', form).textContent = msg ?? ''; };

  const listFor = (f) => {
    if (f.suggest === 'fits') return FIT_SUGGESTIONS;
    if (f.suggest === 'places') return state.sugg.places;
    return state.sugg[f.suggest] ?? [];
  };

  // refreshGhost shows the suggestion for the field as gray text after what is typed.
  function refreshGhost(f) {
    const el = input(f.key);
    const box = el.closest('.fld');
    const sug = f.suggest && document.activeElement === el ? suggestion(el.value, listFor(f)) : '';
    $('.ghost', box).innerHTML = sug ? `<span class="typed">${esc(el.value)}</span>${esc(sug.slice(el.value.length))}` : '';
    $('.take', box).hidden = !sug;
    return sug;
  }

  function acceptSuggestion(f) {
    const sug = refreshGhost(f);
    if (!sug) return false;
    const el = input(f.key);
    el.value = sug;
    el.setSelectionRange(sug.length, sug.length);
    refreshGhost(f);
    return true;
  }

  // leave replaces what was typed by what it was read as, or says why it can't be read.
  function leave(f) {
    const el = input(f.key);
    const r = normalizeField(f.key, el.value, ctx());
    if (r.error) {
      showError(r.error);
      return false;
    }
    if (r.value !== el.value) el.value = r.value;
    showError('');
    // Posted is filled in with the time you leave the first field, Pay, in a new form.
    if (f.key === 'pay' && el.value.trim() !== '' && !state.editing && input('postedAt').value.trim() === '') {
      input('postedAt').value = whenInput(app.now(), app.settings().timezone);
    }
    return true;
  }

  FIELDS.forEach((f, idx) => {
    const el = input(f.key);
    el.addEventListener('focus', () => {
      if (state.prefilled.has(f.key)) el.select(); // the first key typed replaces a carried-over value
      refreshGhost(f);
    });
    el.addEventListener('blur', () => {
      leave(f);
      refreshGhost(f);
    });
    el.addEventListener('input', () => {
      state.prefilled.delete(f.key);
      refreshGhost(f);
    });
    el.addEventListener('keydown', (e) => {
      if (['Backspace', 'ArrowLeft', 'ArrowRight', 'Delete'].includes(e.key) && state.prefilled.has(f.key)) {
        state.prefilled.delete(f.key); // edit the carried-over value instead of replacing it
        if (e.key !== 'Backspace' && e.key !== 'Delete') el.setSelectionRange(el.value.length, el.value.length);
      }
      if (e.key === 'Tab' && !e.shiftKey && acceptSuggestion(f)) {
        e.preventDefault();
      } else if (e.key === 'Enter') {
        e.preventDefault();
        if (!leave(f)) return;
        if (idx >= ENTER_SUBMITS_FROM) app.submit();
        else focusNext(idx);
      } else if (e.key === 'Escape') {
        el.blur();
        app.command();
      } else if (e.key === 'x' && e.ctrlKey && el.selectionStart === el.selectionEnd) {
        e.preventDefault(); // Ctrl+X cuts when text is selected, and closes the route otherwise
        app.closeNow();
      } else if ((e.key === '?' && el.value === '') || e.key === 'F1') {
        e.preventDefault();
        app.help();
      }
    });
  });

  function focusNext(idx) {
    for (let i = idx + 1; i < FIELDS.length; i++) {
      const el = input(FIELDS[i].key);
      if (el.offsetParent !== null) { // skip fields hidden on a phone
        el.focus();
        return;
      }
    }
    app.submit();
  }

  form.addEventListener('submit', (e) => {
    e.preventDefault();
    app.submit();
  });
  form.addEventListener('mousedown', (e) => {
    if (e.target.closest('.take')) e.preventDefault(); // keep the field's focus while tapping
  });
  form.addEventListener('click', (e) => {
    const take = e.target.closest('.take');
    if (take) {
      const f = FIELDS.find((x) => x.key === take.closest('.fld').dataset.key);
      acceptSuggestion(f);
      input(f.key).focus();
    }
    const role = e.target.closest('[data-role]')?.dataset.role;
    if (role === 'close-save') app.closeNow();
    if (role === 'cancel') app.cancelEdit();
    if (role === 'more') {
      form.classList.toggle('show-more');
      e.target.textContent = form.classList.contains('show-more') ? 'Fewer fields' : 'More fields';
    }
  });

  return {
    values,
    focus(key = 'pay') { input(key).focus(); },
    // setValues fills the fields; prefilled names the ones whose first keystroke should replace them.
    setValues(v, prefilled = []) {
      for (const f of FIELDS) input(f.key).value = v[f.key] ?? '';
      state.prefilled = new Set(prefilled.filter((k) => (v[k] ?? '') !== ''));
      showError('');
      for (const f of FIELDS) refreshGhost(f);
      if (FIELDS.some((f) => MORE.has(f.key) && (v[f.key] ?? '') !== '')) form.classList.add('show-more');
    },
    // blank is the form for a new route: Fit starts as easy, and the carrier, origin and vendor of
    // the last route are carried over.
    blank(carry = {}) {
      state.editing = false;
      $('.editing', form).hidden = true;
      $('[data-role=cancel]', form).hidden = true;
      $('[data-role=add]', form).textContent = 'Add route';
      this.setValues({ fit: DEFAULT_FIT, carrier: carry.carrier, origin: carry.origin, vendor: carry.vendor }, ['fit', 'carrier', 'origin', 'vendor']);
    },
    edit(v, label) {
      state.editing = true;
      const note = $('.editing', form);
      note.textContent = `Editing ${label}`;
      note.hidden = false;
      $('[data-role=cancel]', form).hidden = false;
      $('[data-role=add]', form).textContent = 'Save changes';
      this.setValues(v);
    },
    get editing() { return state.editing; },
    error: showError,
    // leaveAll normalises every field; it says whether all of them read.
    leaveAll() { return FIELDS.every((f) => leave(f)); },
    setSuggestions({ carriers, vendors, places }) { state.sugg = { carriers, vendors, places }; },
    setReadOnly(on) { $$('input, button', form).forEach((el) => { el.disabled = on; }); },
  };
}
