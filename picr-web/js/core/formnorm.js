// Normalising the form's fields as you leave them: what was typed is replaced by what it means
// ("5 39" by "5h:39m", "e" by "easy", "3pm" by the full date, time and zone), so it can be reviewed
// before Enter adds the route. A field that does not read is left as typed, with the reason on the
// error line. Ported from picr's formnorm.go, and routeFromForm from its form-to-route code.

import { FIELDS } from './fields.js';
import {
  Fit, fitString, formatDuration, parseBool, parseDuration, parseFit, parseMoney, parseNumber, parseWhole, trim,
} from './parse.js';
import { parseWhen, whenInput } from './when.js';
import { withHomeState } from './states.js';

const label = (key) => FIELDS.find((f) => f.key === key).label.toLowerCase();

// normalizeField rewrites a field's value in the form the route would show it in. It returns
// {value, error}: on error the value is the text as typed. A blank field is left alone. values has
// the other fields (Closed reads a time alone on the day in Posted); now is the current time.
export function normalizeField(key, text, { settings, now, values = {} }) {
  const v = text.trim();
  if (v === '') return { value: text, error: null };
  const tz = settings.timezone;
  try {
    switch (key) {
      case 'pay': return ok(trim(parseMoney(v)));
      case 'miles': return ok(trim(parseNumber(v, 'miles')));
      case 'duration': case 'travelDuration': return ok(formatDuration(parseDuration(v)));
      case 'deliveries': case 'items': return ok(String(parseWhole(v, label(key))));
      case 'postedAt': case 'closedAt': {
        let base = now;
        if (key === 'closedAt') {
          try {
            base = parseWhen(values.postedAt ?? '', now, tz); // a time alone is on the day it was posted
          } catch { /* no usable Posted: today */ }
        }
        try {
          return ok(whenInput(parseWhen(v, base, tz), tz));
        } catch (e) {
          throw new Error(`${label(key)}: ${e.message}`);
        }
      }
      case 'fit': return ok(fitString(parseFit(v)));
      case 'multiPickup': return ok(parseBool(v, 'multi-pickup') ? 'y' : 'n');
      case 'origin': case 'destination': return ok(withHomeState(v, settings.homeState));
      case 'heaviestLb': case 'totalLb': case 'maxDimIn': case 'travelMiles':
        return ok(trim(parseNumber(v, label(key))));
      default: return ok(text);
    }
  } catch (e) {
    return { value: text, error: e.message };
  }
}

const ok = (value) => ({ value, error: null });

// routeFromForm builds a route from the form's values (strings by field key). It throws the
// reason a required field can't be read. Posted blank means now, as in picr; Closed blank means
// open. A pasted-in field is read the same way normalizeField reads it.
export function routeFromForm(values, { settings, now }) {
  const tz = settings.timezone;
  const v = (k) => (values[k] ?? '').trim();
  const need = (k, name) => {
    if (v(k) === '') throw new Error(`${name} is required`);
  };
  need('pay', 'pay');
  need('miles', 'miles');
  need('duration', 'duration');
  need('deliveries', 'deliveries');
  const miles = parseNumber(v('miles'), 'miles');
  if (miles <= 0) throw new Error('miles must be more than zero');
  const r = {
    pay: parseMoney(v('pay')),
    miles,
    duration: parseDuration(v('duration')),
    deliveries: parseWhole(v('deliveries'), 'deliveries'),
  };
  const fit = parseFit(v('fit'));
  if (fit !== Fit.Unknown) r.fit = fit;
  if (parseBool(v('multiPickup'), 'multi-pickup')) r.multiPickup = true;
  for (const k of ['carrier', 'vendor']) if (v(k)) r[k] = v(k);
  for (const k of ['origin', 'destination']) if (v(k)) r[k] = withHomeState(v(k), settings.homeState);
  if (v('items')) r.items = parseWhole(v('items'), 'items');
  for (const k of ['heaviestLb', 'totalLb', 'maxDimIn', 'travelMiles']) {
    if (v(k)) {
      const n = parseNumber(v(k), label(k));
      if (n > 0) r[k] = n;
    }
  }
  if (v('travelDuration')) r.travelDuration = parseDuration(v('travelDuration'));
  r.postedAt = v('postedAt') ? parseWhen(v('postedAt'), now, tz) : now;
  if (v('closedAt')) {
    r.closedAt = parseWhen(v('closedAt'), r.postedAt, tz);
    if (r.closedAt < r.postedAt - (r.postedAt % 60000)) throw new Error('closed is before the route was posted');
  }
  return r;
}

// formFromRoute is the form's values for a route, the way they are shown when it is edited.
export function formFromRoute(r, { settings }) {
  const tz = settings.timezone;
  const n = (x) => (x ? trim(x) : '');
  return {
    carrier: r.carrier ?? '',
    vendor: r.vendor ?? '',
    pay: trim(r.pay),
    miles: trim(r.miles),
    duration: formatDuration(r.duration),
    deliveries: String(r.deliveries),
    postedAt: whenInput(r.postedAt, tz),
    closedAt: whenInput(r.closedAt, tz),
    fit: fitString(r.fit ?? 0),
    multiPickup: r.multiPickup ? 'y' : '',
    origin: r.origin ?? '',
    destination: r.destination ?? '',
    items: n(r.items),
    heaviestLb: n(r.heaviestLb),
    totalLb: n(r.totalLb),
    maxDimIn: n(r.maxDimIn),
    travelMiles: n(r.travelMiles),
    travelDuration: r.travelDuration ? formatDuration(r.travelDuration) : '',
  };
}
