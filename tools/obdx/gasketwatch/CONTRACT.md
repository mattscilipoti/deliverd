# Recorder data contract, as seen by the head-gasket watch

Step 0 of the head-gasket watch plan. Written 2026-11-16 from `store/store.go`, `sampling/sampling.go`, `decode/decode.go` and the real file `archive/db-2026-11/obdx-2026-11.db` (read only). Everything marked [observed] was measured in that file; [code] comes from the source.

## What the store is
- One SQLite file per month, `obdx-YYYY-MM.db` [code]. Timestamps are Unix milliseconds, UTC [observed].
- `store.Reader` (read only) opens the current month and attaches the previous one: `Latest`, `Series(name, since)`, `RecentSessions(n)`, `RecentMarkers(n)` [code]. Nothing yet reads `raw` or `details`.
- Tables: `channels`, `sessions(start_ts, end_ts, trigger, note)`, `markers(ts, kind, detail)`, `raw(ch, ts, payload)`, `decoded(ch, ts, value)`, `details(ch, ts, text)`.

## Channels the watch can use now
| Channel | Rate | Unit / meaning | Rows [observed, 2026-11] |
|---|---|---|---|
| coolant | 1 s | C, engine ECU 7E0 PID 05 | 8652 |
| rpm, speed, load, throttle | 1 s | rpm, km/h, %, % | about 8630 each |
| ambient, intake_air, voltage, run_time, coolant_hybrid | 30 s | C, C, V, s since engine start, C | 297 each |
| dtc_stored / pending / permanent | session start, then hourly | value = number of codes | 16 each, all 0 |
| odometer | session start | miles | 12 |
| mg1_inv, mg2_inv, inv_coolant (and the max channels) | 30 s | inverter temps, verified | 297 each |

Raw is stored for every channel, including the seven `hv_*` blocks (297 rows each, no decoder). Coverage so far: **3 days and 12 hours** (2026-11-13 02:34 to 2026-11-16 14:15 UTC), 16 sessions. That is far too little for any weeks-long trend; the tool must say so.

## Findings that shape the design
1. **DTC codes are only in `raw`.** `decoded` holds a count. The code list is the raw payload (`4300` = mode 03 reply, zero codes). `details` is empty, so the watch must decode code pairs from `raw` (the code for this lives in `decode/`, `dtc("43")`) or a small reader must be added to `store`. Which codes are present, and since when, cannot be told from `decoded` alone.
2. **Engine starts are not recorded as events.** Derive them: `run_time` (30 s samples) resets to 0 at a start, and `rpm` goes from 0 to above 0. In a Prius the engine also stops and restarts while driving, so a start inside a drive is not a cold start. Candidates for a true cold start: first engine start of a session with `coolant` within 8 C of `ambient` (the same test as `startup.go`). `run_time` at 30 s resolution limits start-time accuracy to about 30 s; `rpm` at 1 s is better.
3. **Sessions are ECU-awake periods**, not drives (trigger `ecu-awake`, note carries the adapter voltage). One session can hold several engine starts. Session starts are the natural point for the cold-start check.
4. **Gaps are explained by markers**: `adapter-lost`, `adapter-regained`, `bus-active`, `bus-silent`, `recorder-start/stop`, `paused`, `resumed`, `decode-error`, `session-end`, `mark`. Short `bus-active`/`bus-silent` flips (3 to 7 s) appear. Readings are not stored when unavailable, so a missing sample means missing data, never a normal reading.
5. **Misfire counts are not captured** (no mode 06 channel in `sampling.Registry`). Mode 06 has never been tried on this car. The only misfire evidence available now is a P0300 to P0304 code in the DTC raw payload. See plan Step 3.
6. **No freeze-frame (mode 02) channel.** Context for a code must come from the readings at the time it first appeared.
7. **No coolant-level channel**: it needs the user's own observations (separate file).
8. Coolant exists twice (7E0 `coolant`, 7E2 `coolant_hybrid`); use `coolant` and compare the other as a cross-check.
9. The `store.Reader` queries only the current and previous month, so a 90-day baseline would need a wider reader (a list of month files).

## Gaps to settle before any recorder change
- Mode 06 misfire counters (needs exploration through `obdx`, then a new session-category channel at the END of `sampling.Registry`).
- Whether the engine-start events should be written by the recorder as markers (cleaner for every reader) or derived by the watch each time. Deriving is the default; no recorder change.
