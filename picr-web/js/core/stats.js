// The typical-values row above the table: mean, median and middle half of a column, and how each is
// shown. Ported from picr's norm.go.

import { cfg } from './config.js';

// What the typical-values row shows. n steps through them.
export const NORM_VIEWS = ['median', 'middle half', 'mean', 'off'];
export const NORM_LABELS = ['median', 'mid 50%', 'mean', ''];

// percentile is the p-th (0 to 1) value of a sorted list, interpolating between neighbours.
export function percentile(sorted, p) {
  if (sorted.length === 0) return 0;
  const pos = p * (sorted.length - 1);
  const lo = Math.floor(pos);
  const hi = Math.ceil(pos);
  return sorted[lo] + (sorted[hi] - sorted[lo]) * (pos - lo);
}

export function median(v) {
  return statsOf(v).median;
}

// statsOf summarises one column over the routes shown.
export function statsOf(vals) {
  if (vals.length === 0) return { n: 0, mean: 0, median: 0, q1: 0, q3: 0, lo: 0, hi: 0 };
  const sorted = [...vals].sort((a, b) => a - b);
  const sum = sorted.reduce((a, b) => a + b, 0);
  return {
    n: sorted.length,
    mean: sum / sorted.length,
    median: percentile(sorted, 0.5),
    q1: percentile(sorted, 0.25),
    q3: percentile(sorted, 0.75),
    lo: sorted[0],
    hi: sorted[sorted.length - 1],
  };
}

// side says whether v is far above the column's middle half (+1), far below it (-1) or not far
// from it (0). A column with fewer than deviationMinRoutes routes marks nothing.
export function side(st, v) {
  if (st.n < cfg.deviationMinRoutes) return 0;
  const width = st.q3 - st.q1;
  if (v > st.q3 + cfg.deviationFence * width) return 1;
  if (v < st.q1 - cfg.deviationFence * width) return -1;
  return 0;
}

// normText is a column's cell in the typical-values row. format is the column's own formatter, so
// the numbers look like the ones below them. The middle-half view shows the range when it fits in
// width characters and the median otherwise, so a column never overflows.
export function normText(view, st, format, width) {
  if (view === 2) return format(st.mean);
  if (view === 1) {
    const r = `${format(st.q1)}–${format(st.q3)}`;
    if (r.length <= width) return r;
  }
  return format(st.median);
}
