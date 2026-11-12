# obdx data store: design decisions and sizing

Status: **decisions made 2026-11-11, nothing recorded yet.** Built so far: the sampling config (`obdx -showconfig`). Numbers come from `design/sizing.py`; rerun it when the plan changes. Items marked **open** are still to decide.

## The rule

**One process talks to the OBD adapter: the recorder. Everything else reads the database it writes.**

These adapters accept one BLE connection at a time [unverified here: assumed from how they work; the connect failures of 2026-11-11 might be a second client holding it, which is not confirmed]. With a single owner, `coolmon`, `obdx-tui`, the scheduled jobs and other apps never contend for it.

## Decisions (2026-11-11)

1. **Raw is stored for every channel, standard PIDs included.** Priorities were clear, then reliable, then sparse:
   - *Clear:* one rule, every reading is stored exactly as received.
   - *Reliable:* nothing is lost; any decoding can be redone or corrected from raw.
   - *Sparse:* about 86 MB a month extra (173 MB against about 87 MB for raw-only-for-undecoded). Accepted.
   - Sparseness we keep because it costs no clarity: a compact schema (integer milliseconds, integer channel ids, `WITHOUT ROWID`); whole-number values are stored by SQLite as 1 to 2 byte integers automatically; closed months are compressed.
   - Rejected for now: storing only on change (gaps make the data harder to read and hide "sensor stuck" evidence), and dropping raw for standard PIDs.
2. **`coolmon` reads the database.** Try it and measure the delay. The expected lag is one to two seconds (a commit each second plus a read-only connection). If that is too slow for the level-5 alert, there are other ideas (the user has some; one is the recorder publishing the latest values on a local socket).
3. **Exploration goes through `obdx`.** `-probe`, `-sweep`, `-scan`, `-canmap`, `-session` and `-listen` become requests to the running recorder over a local control socket. The recorder pauses normal sampling, runs the job itself, streams the output back, then resumes. With no recorder running they run directly, as they do today. Forced runs from `obdx-tui` use the same route. The pause is recorded (see `markers`) so a gap is never mistaken for a quiet car.
4. **Scheduled and monitoring jobs read the database; they do not touch the adapter.** Cron (or anything else) tells the monitoring tool to evaluate now, and it works from stored data. Section "What the recorder must gather" checks that it has everything.

## Layers

1. **Recorder.** Owns the adapter. Reads the channels in the sampling plan and writes **raw** rows: time, channel, payload bytes. It only reassembles multi-frame replies and names the channel. One transaction per second.
2. **Decoder (the "OBD processor").** A table of channel to decoding function, each with a version. For channels with a verified decoding it writes a **decoded** row in the same transaction as the raw row. Unverified channels (the hybrid-ECU blocks) have raw rows only. A decoding is added only after it is verified (the rules in `OBD-NOTES.md`).
3. **Apps.** Read decoded values through views. For undecoded channels they read raw and analyse it themselves until a decoding is verified. When a decoding is added or corrected, a `redecode` job rebuilds the decoded rows from raw.

## Recorder states

| State | When | What it does |
|---|---|---|
| **searching** | adapter not in range | scan for the adapter every 30 s (value to tune) |
| **watching** | adapter connected, engine ECU not answering | one cheap request (coolant) every 3 s (value to tune), so the start of a cold start is caught within seconds |
| **recording** | engine ECU answering | the sampling plan; session-category channels read at the start |
| **paused** | running an exploration job or forced request | nothing else is read; a marker row is written |

A **session** starts when the ECU begins to answer and ends when it has not answered for about two minutes; the session-category channels are read at the start and the trouble codes again at the end.

## Sampling plan (user configurable)

Three categories under `sampling` in `~/.config/obdx/config.json`. `obdx -showconfig` shows what is in effect and the request budget. Defaults:

| Category | When | Default channels |
|---|---|---|
| **fast** | every 1 s while the car is awake | coolant, rpm, speed, load, throttle |
| **slow** | every 30 s while the car is awake | ambient, voltage, intake air, run time, hybrid-ECU coolant, and the seven candidate hybrid-ECU blocks (`2101 2161 2162 2170 2171 2174 2175`) |
| **session** | once per session (start; trouble codes again at the end) | odometer, stored / pending / permanent trouble codes |

Budget: **5.4 requests per second, 89% of the measured 6.1** (three timed sweeps: 5.8, 6.6, 5.8). That is tight: a late reading is skipped, not queued. Reading the odometer needs monitor mode (about 4 seconds with no requests), so it stays in the session category.

"Record everything" is limited by that budget: the other 80-odd blocks the hybrid and engine ECUs answer cannot all be added at these rates. **Decided 2026-11-11: add a fourth category, "survey"**, which cycles through the remaining blocks in spare capacity (about 0.7 requests per second, so one pass every few minutes). It is lowest priority: it yields to every other category and is skipped when the budget is tight. Raw rows only. Whether it is on by default, and its block list, are still to settle when the recorder is built (the sampling config does not have it yet).

## What the recorder must gather for the monitoring jobs

The snapshot logger and cold-start tracker today read these directly; from the database they need:

| Needed | Channel | Category | How fresh |
|---|---|---|---|
| coolant, rpm, speed | `coolant`, `rpm`, `speed` | fast | 1 s |
| load | `load` | fast | 1 s |
| hybrid-ECU coolant, run time, ambient, voltage | `coolant_hybrid`, `run_time`, `ambient`, `voltage` | slow | up to 30 s old |
| odometer | `odometer` | session | at session start |
| stored and pending trouble codes | `dtc_stored`, `dtc_pending` | session | at session start and end |

So yes, the recorder already gathers what they need. Two additions it must support: the **watching** state (so the first seconds of a cold start are captured), and **read-now commands** over the control socket, for the cases that want something fresher than the schedule (a forced snapshot wanting trouble codes right now).

## Sizing

Assumptions: car awake **4 to 12 hours a day, drawn at random (mean 8 h)**; many real days are 12 to 14, so treat the 12-hour worst case as the planning case; the sampling plan above; synthetic byte values, so only row sizes (which depend on layout, not values) are trustworthy. SQLite, `WITHOUT ROWID`, primary key (channel, time).

| | Raw table | Decoded table |
|---|---|---|
| Bytes per row (measured) | 20 | 18 |
| Rows per day (mean) | 155,500 | 148,800 |
| Rows per month / year | 4.7 million / 57 million | similar |
| **Monthly file** (2000 simulated months) | median 92 MB; 5th to 95th percentile 84 to 99; max 107 | median 81 MB; 74 to 87 |
| Worst case month (31 days at 12 h) | 142 MB | about 125 MB |
| Per year | about 1.1 GB | about 1.0 GB |

A monthly file with both tables is about **173 MB (158 to 186 typical; about 270 MB in the worst case, so plan for 300 and warn at 400)**.

### File layout and retention (best guess; revisit as we learn)

- **One SQLite file per month**: `obdx-2026-11.db`, raw and decoded together. Write-ahead log on, one commit per second. A closed month is never written again.
- **Active** = the current month. Readers open the current and previous month together (`ATTACH`) so views work across a month boundary.
- **Closed months** stay uncompressed for 3 months for fast queries, then are compressed (zstd) into `archive/`. Compression is **unmeasured**; I'd guess 4 to 8 times, roughly 20 to 45 MB a month.
- **Yearly rollup**, kept forever: one row per decoded channel per minute (count, min, mean, max). About 4,800 rows a day, about **50 MB a year** (estimate), or about 10 MB at five-minute resolution.
- **Steady state on disk**: the current plus three recent months (about 700 MB), eight compressed months (about 200 to 350 MB), rollups: **about 1 GB** after the first year, then growing by roughly 0.3 to 0.6 GB a year. Comfortable on a Pi's SD card.
- **Retention**: raw 12 months, decoded 24 months, rollups forever. All changeable.

Why monthly files rather than one archive of everything: a single file works to a few GB, but every backup, vacuum or copy touches all of it and one corruption affects all history. Monthly files are bounded, closed ones are immutable (copy once, done), and old months can be moved or dropped.

### Schema sketch (per monthly file)

- `meta(key, value)`: schema version, month, recorder version.
- `channels(id, name, kind, header, request, decoder, decoder_version)`: dictionary; names from `sampling.Registry`.
- `sessions(id, start_ms, end_ms, trigger, note)`: an engine-ECU-awake period, with a note (ambient, car state).
- `markers(ts_ms, kind, detail)`: recorder started or stopped, adapter lost or regained, paused for a job and why, so a gap can be explained.
- `raw(ts_ms, ch, payload)`: primary key (ch, ts_ms), `WITHOUT ROWID`.
- `decoded(ts_ms, ch, value)`: same key.
- Views, for example `latest` (newest row per channel) and one per decoded channel.
- Times are UTC epoch milliseconds in the database; display converts to local time. (The JSON-lines logs use local RFC 3339; keep that difference in mind.)

## Still open

Where the recorder runs (laptop service or a Pi in the car); how apps find the database path (a config key); the decoder-versioning scheme; the control socket's protocol and how output streams back to `obdx -sweep` and friends; whether the system log (`events.jsonl`) moves into the database; compression settings; a size guard when a month passes 400 MB; and **`modernc.org/sqlite` (pure Go, keeps `CGO_ENABLED=0`) is unverified on arm64 for a Raspberry Pi**.
