// US state names and codes: normalising a state, splitting "City, ST", and adding or dropping the
// home state in a place. Ported from picr's states.go.

const STATE_NAMES = {
  alabama: 'AL', alaska: 'AK', arizona: 'AZ', arkansas: 'AR', california: 'CA',
  colorado: 'CO', connecticut: 'CT', delaware: 'DE', 'district of columbia': 'DC',
  florida: 'FL', georgia: 'GA', hawaii: 'HI', idaho: 'ID', illinois: 'IL',
  indiana: 'IN', iowa: 'IA', kansas: 'KS', kentucky: 'KY', louisiana: 'LA',
  maine: 'ME', maryland: 'MD', massachusetts: 'MA', michigan: 'MI', minnesota: 'MN',
  mississippi: 'MS', missouri: 'MO', montana: 'MT', nebraska: 'NE', nevada: 'NV',
  'new hampshire': 'NH', 'new jersey': 'NJ', 'new mexico': 'NM', 'new york': 'NY',
  'north carolina': 'NC', 'north dakota': 'ND', ohio: 'OH', oklahoma: 'OK', oregon: 'OR',
  pennsylvania: 'PA', 'rhode island': 'RI', 'south carolina': 'SC', 'south dakota': 'SD',
  tennessee: 'TN', texas: 'TX', utah: 'UT', vermont: 'VT', virginia: 'VA',
  washington: 'WA', 'west virginia': 'WV', wisconsin: 'WI', wyoming: 'WY',
};

const STATE_CODES = new Set(Object.values(STATE_NAMES));

export const DEFAULT_HOME_STATE = 'MD';

// normalizeState turns "MD", "md", "D.C.", "Maryland" or "west virginia" into the two-letter
// code, or returns null for anything that isn't a US state or DC.
export function normalizeState(s) {
  s = s.replaceAll('.', '').trim().toLowerCase();
  if (Object.hasOwn(STATE_NAMES, s)) return STATE_NAMES[s];
  const c = s.toUpperCase();
  return c.length === 2 && STATE_CODES.has(c) ? c : null;
}

const words = (s) => s.split(/\s+/).filter(Boolean);

// splitState separates a trailing state from a place and gives it as a two-letter code:
// "Sterling, VA", "Sterling VA", "Sterling, Virginia" and "Sterling Virginia" all give
// ["Sterling", "VA"]. Without a comma a two-letter state must be upper case, so "in" and "or" stay
// ordinary words, and a state name needs a place in front of it ("Virginia Beach" is not split).
export function splitState(s) {
  s = s.trim();
  const i = s.lastIndexOf(',');
  if (i >= 0) {
    const code = normalizeState(s.slice(i + 1));
    return code ? [s.slice(0, i).trim(), code] : [s, ''];
  }
  const w = words(s);
  for (let k = 3; k >= 1; k--) {
    if (w.length <= k) continue;
    const tail = w.slice(-k).join(' ');
    if (k === 1 && tail.length === 2 && tail !== tail.toUpperCase()) continue;
    const code = normalizeState(tail);
    if (code) return [w.slice(0, -k).join(' '), code];
  }
  return [s, ''];
}

// displayPlace is a place as it is shown: the state, if there is one, as its two-letter code
// after a comma ("Glen Burnie, Maryland" is "Glen Burnie, MD").
export function displayPlace(s) {
  const [place, state] = splitState(s);
  return state ? `${place}, ${state}` : s.trim();
}

// withHomeState is a place as it is shown and saved, with the home state added when it names
// none: "Bowie" is "Bowie, MD" for home MD. Blank stays blank, and so does a place when there is
// no home state.
export function withHomeState(s, home) {
  s = s.trim();
  if (s === '') return '';
  const code = normalizeState(s);
  if (code) return code; // just a state, as in "Virginia"
  const [, state] = splitState(s);
  if (state || !home) return displayPlace(s);
  return `${s}, ${home}`;
}
