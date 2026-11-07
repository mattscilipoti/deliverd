// The form's fields, in picr's order: their keys, labels, hints and required marks. The form is
// two columns, filled down the first and then down the second; on a phone it is one list.

export const FIELDS = [
  { key: 'carrier', label: 'Carrier', hint: 'Roadie, DoorDash (optional)', suggest: 'carriers' },
  { key: 'vendor', label: 'Vendor', hint: 'Walmart, CVS, Omaha Steaks (optional)', suggest: 'vendors' },
  { key: 'pay', label: 'Pay $', hint: '', required: true, mode: 'decimal' },
  { key: 'miles', label: 'Miles', hint: '', required: true, mode: 'decimal' },
  { key: 'duration', label: 'Duration', hint: '1h:30m, 5 39 or 90m', required: true },
  { key: 'deliveries', label: 'Deliveries', hint: '', required: true, mode: 'numeric' },
  { key: 'postedAt', label: 'Posted', hint: '3:45pm or 11/2 3pm' },
  { key: 'closedAt', label: 'Closed', hint: 'blank = open; ctrl+x closes now' },
  { key: 'fit', label: 'Fit', hint: 'easy, tight or no (optional)', suggest: 'fits' },
  { key: 'multiPickup', label: 'Multi-pickup', hint: 'y or n (optional)' },
  { key: 'origin', label: 'Origin', hint: 'city, state (optional)', suggest: 'places' },
  { key: 'destination', label: 'Destination', hint: 'city, state (optional)', suggest: 'places' },
  { key: 'items', label: 'Items', hint: 'how many (optional)', mode: 'numeric' },
  { key: 'heaviestLb', label: 'Heaviest lb', hint: 'the heaviest one (optional)', mode: 'decimal' },
  { key: 'totalLb', label: 'Total lb', hint: 'all of them (optional)', mode: 'decimal' },
  { key: 'maxDimIn', label: 'Max dim in', hint: 'longest side, inches (optional)', mode: 'decimal' },
  { key: 'travelMiles', label: 'Travel mi', hint: 'getting there (optional)', mode: 'decimal' },
  { key: 'travelDuration', label: 'Travel dur', hint: '1h:30m, 5 39 or 90m (optional)' },
];

export const DEFAULT_FIT = 'easy'; // what Fit starts as for a new route; clear it to leave the fit unknown
export const FIT_SUGGESTIONS = ['easy', 'tight', 'no'];
