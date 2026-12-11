# obdx data store: design decisions and sizing

Status: **`obdx -record` built 2026-11-12; not yet run against the car.** Built so far: the sampling config (`obdx -showconfig`), the decoder (`decode/`) and the database writer and reader (`store/`), tested with fake data only. The recorder loop (`recorder/`) is built and tested against a fake car with a virtual clock. `obdx -record` (BLE link in `elmble/`, wiring in `record.go`) and `obdx -dbstatus` are built and tested with a fake car and in the container without Bluetooth (it searches, backs off and stops cleanly); **not yet run against the car**. Built 2026-11-13, untested on the car: the control socket (`ctl/`). Not built: the survey category, switching the consumers over. Numbers come from `design/sizing.py`; rerun it when the plan changes. Items marked **open** are still to decide.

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
| **listening** | adapter connected, engine ECU not answering | one cheap request (coolant) every 3 s (value to tune), so the start of a cold start is caught within seconds |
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

So yes, the recorder already gathers what they need. Two additions it must support: the **listening** state (so the first seconds of a cold start are captured), and **read-now commands** over the control socket, for the cases that want something fresher than the schedule (a forced snapshot wanting trouble codes right now).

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

## Built so far (2026-11-12)

- `decode/`: pure functions, raw bytes to a value, versioned. Raw payload for PIDs is the reply from the response byte (`41 05 7B`); odometer is the 8-byte CAN frame; trouble codes decode to a count plus the code text. The hybrid blocks have no decoder.
- `store/`: `Open/Add/Flush/Marker/StartSession/EndSession/Close`, `Redecode(file, channels...)`, and a read-only `Reader` (`Latest`, `Series`) that attaches the previous month. Channel ids are the registry position plus one; the registry is append-only and a test pins the order. Decode failures keep the raw row, count the error and write one marker per channel.
- **Measured size** (`TestSizeOfADay`, one simulated 8 h day, both tables): 155,520 raw rows, 6.9 MB, 44 bytes per raw row with its decoded row, so about **206 MB per 30-day month at 8 h**. That is 19% above the 173 MB estimate. The test uses random, uncompressible values and 22-byte block payloads, so real files should differ; recheck with real data. Plan for 300 MB still holds; the 12 h case would be about 310 MB, so raise the plan to 350 and the warning to 450 until real files say otherwise.
- `modernc.org/sqlite` v1.62.0 builds with `CGO_ENABLED=0` for amd64 and cross-compiles for arm64. It has **not been run on arm64**.

- `recorder/`: states searching, listening, recording and paused, behind an `Adapter` interface and a `Clock`, so a day runs in a fraction of a second. It sends only services 01, 03, 07, 0A and 21 (checked when the plan is loaded). A reply is stored only when positive; a missing or negative reply is counted, not stored. For each request it keeps the reply from the expected ECU (request ID plus 8; the broadcast ID 7DF counts as the engine ECU 7E8, so other ECUs' trouble codes are **not** recorded). `Do(ctx, reason, fn)` gives a job exclusive use of the adapter, writes `paused` and `resumed` markers, then resets the adapter (`ATAR`) and the header; this is the hook for probe, sweep, scan and read-now. Tests: cold start caught within 4 s, session ends within 2 s of the car going quiet, link loss and recovery, pause and resume.
- **Finding: the default plan does not quite keep up.** With the fake car at 0.16 s per request, **5.9% of the fast readings are dropped** (3,355 of 3,590 coolant rows an hour). The hybrid-ECU group is read as a burst: 9 requests and 2 header switches, which the simulation charges at 0.16 s each (the switch cost is an assumption; a real `ATSH` may be much cheaper). The burst takes about 1.8 s, which uses up about two 1-second slots of the fast channels. The plan fits the adapter's capacity (86 to 89%); the loss comes from bursts not fitting between fast slots, not from lack of capacity. Measured by `recorder/budget_test.go` (latency assumed, not measured on the real adapter):

  | Slow group | Fast readings dropped |
  |---|---|
  | default: 12 channels every 30 s | 5.9% |
  | same, every 60 s | 2.9% |
  | same, every 120 s | 1.5% |
  | 5 standard channels only, 30 s (no hv blocks) | 0.1% |
  | none | 0.0% |

  So the seven hv blocks are the cost. Options: keep the default (a 2 to 3 second hole in the fast series every 30 s); read the hv blocks every 60 s; or move them to the survey category. **Open: choose.** The real adapter may differ from 0.16 s per request.
- Open item found while building: the plan says trouble codes are read again at the end of a session, but at the end the ECU has stopped answering. Currently they are read at session start only; a periodic re-read (say every 15 minutes) would fix it.

## TODO (2026-11-12, user)

Nobody drives 24 hours a day, so do not look for the car at full rate all the time, and still catch it quickly when it appears.
- **Searching (no adapter):** back off in steps, 30 s, 1 min, 5 min, 15 min, then every hour or two. The cap is hours, not minutes: when the adapter is away it is likely away for hours, and the reset on wake catches the return. Longer delays buy a quieter log, less laptop battery and Bluetooth radio use, less contention with other devices on the 2.4 GHz band, and not competing with the phone for the adapter (a hypothesis); each failed attempt also writes an event. Reset to 30 s on laptop wake (the resume unit tells the recorder over the control socket), on recorder start, on a `wake` command from any app, and during the hours when past sessions say the car is usually in use (learned from `sessions`).
- **Listening (adapter connected, car asleep): passive, decided by the 2026-11-12 wake experiment** (OBD-NOTES.md section 9). The bus is silent when the car sleeps (35 min 29 s with zero frames) and traffic appears in the first 1.5 s window of a wake. So the recorder listens (`ATMA`) and reads `ATRV` instead of polling, and sends nothing while the bus is silent. Bus traffic alone is not a drive: bursts of 3 to 12 s happen when someone just walks up to or away from the car. Adapter voltage tells the state without a request: about 12.0 V IG-ON, 14.2 to 14.9 V READY, 12.4 to 12.7 V asleep or resting (thresholds are a guess from two passes). Proposed rule: on traffic, send one coolant request; start a session only when the engine ECU answers and the voltage or the answer says IG-ON or READY. **Open:** whether requests during a short wake keep the car awake (not tested: buswatch sends nothing). After turn-off the bus stays active about 16 to 20 s, so the 2-minute session-end time is conservative.
- Experiments to settle these are in `EXPERIMENTS.md` (`obdx -capabilities`, `obdx -buswatch`).
- Measure the real cost of `ATSH` and of one request on the adapter; the 5.9% figure depends on both.

## Battery and sample rate (2026-11-12)

Question: the recorder runs on the laptop in the car; is there a sample rate that is kind to the battery? **These are estimates from typical figures, not measurements of this laptop.** `power-check.sh` measures the real numbers (below).

| Part | Assumed cost | Basis |
|---|---|---|
| Laptop awake, screen on | 10 to 20 W | typical ultrabook, assumed |
| Laptop awake, screen dim or off | 4 to 8 W | assumed |
| BLE link held open, idle | about 20 mW | assumed |
| One request (write, reply, parse) | about 5 mJ | assumed |
| Timer wakeups and the 2 s commit | about 20 mW | assumed |

| Plan | Requests per second | Recorder cost while awake | Per 8 hour day |
|---|---|---|---|
| default (fast 1 s, slow 30 s) | 5.4 | about 70 mW | 0.56 Wh |
| fast every 2 s | 2.9 | about 55 mW | 0.44 Wh |
| fast every 5 s | 1.4 | about 47 mW | 0.38 Wh |
| listening, car asleep (passive listen) | 0 | about 30 mW | 0.48 Wh over 16 h |

- **The sample rate hardly matters.** Going from the default to every 5 seconds saves about 23 mW, 0.2 Wh a day: under 0.5% of a 50 Wh battery. The recorder in total is about 1 Wh a day; one screen-on hour costs 10 to 20 Wh.
- **What dominates is whether the laptop is awake and what the screen does.** If it must stay awake in the car, dim or turn off the screen (the recorder does not need it) and plug it into the car's power when possible.
- **Heat matters more than energy for battery life.** Lithium-ion cells age much faster in a hot cabin. Parked in summer sun a car can reach 50 C and more [general knowledge, not measured here]; keep the laptop out of a hot parked car if you can, and use a charge limit (about 80%) if the laptop has one.
- **The settings that matter for the battery are already in the design:** passive listening (nothing sent while the car sleeps), a long search back-off when the adapter is away, and a 2 second commit.
- **The car's 12 V battery:** the adapter draws the same whether or not the laptop is connected. Passive listening sends nothing. Whether requests during a short wake keep the car awake is untested.
- **So: keep the defaults (fast 1 s, slow 30 s).** If you want to cut further, lengthen `fast.interval_s` to 2 in the config; that saves about 15 mW and halves the data.
- **Measured 2026-11-12 (`power-check.sh`, Framework 13, battery BAT1, discharging, 30 samples of 10 s each):** idle 10.02 W (sd 0.21 W), recording 9.90 W (sd 0.22 W). The difference, -0.12 W, is smaller than the noise (about +-0.11 W at 95%), so the recorder's cost is not measurable and is below about 0.1 W, consistent with the estimate of 0.03 to 0.07 W. It was not recorded which state the recorder was in (searching, listening or recording) during that run, so this says nothing yet about the heaviest state, recording.
- **To measure:** unplug the charger, set the screen as it will be in the car, run `power-check.sh idle 5`, then start `obdx -record` and run `power-check.sh recording 5`. The difference of the two means is the recorder's cost.

### Recorder behaviour as built (2026-11-12)

- **Listening is passive.** It listens (`ATMA`, 1.5 s windows) and sends nothing while the bus is silent. On traffic it reads `ATRV` and sends at most one coolant request per 5 s, only when the voltage is at or below 12.25 V (ignition on) or at or above 13.5 V (ready), or the bus has stayed busy 20 s. A session starts only when the engine ECU answers. Voltage thresholds are a guess from two passes of the wake experiment.
- **Session end:** no engine reply for 30 s (the bus is active about 16 to 20 s after turn-off, so the old 2 minutes was too cautious).
- **Search back-off:** 30 s, 1 min, 5 min, 15 min, 1 h, then every 2 h. It starts over on a suspend (a gap of more than 30 s between ticks, detected with the wall clock), on `SIGUSR1`, and when the link is lost. A `resume` marker is written.
- **Trouble codes:** read at session start and again every 60 minutes (`session.interval_s` in the config, default 3600).
- **Commit** every 2 s.
- **Lock:** while it runs it holds `/tmp/obdx.lock`: the cron snapshot (`flock -n`) skips silently, the wake job (`flock -w 60`) gives up after a minute, and the experiments (`flock`, blocking) wait. Stop the recorder before running an experiment until they go through it.
- **Derived channels (built 2026-11-16):** the registry gained five channels of kind `derived` (ids 22 to 26), decoded from a hybrid block's raw bytes and stored in `decoded` only (`decode.Source` names the block; the store writes them with the block reading, `Redecode` rebuilds them from raw). The blocks themselves stay raw. See README.md for the list.
- **Control socket (built 2026-11-13, tested with fakes and the real recorder, not yet on the car):** `<dbdir>/obdx.sock`, newline JSON; a tool asks for a "turn", the recorder pauses through `Do()`, forwards read-only requests, and resumes when the tool ends or hangs up (cap 30 min). The tools use it automatically when a recorder answers (`-direct` overrides); `-capabilities`, `-buswatch`, `-snapshot`, `-startup` are refused while it runs. `-ctl wake|status|mark:<label>` need no turn. Details in README.md.
- **Odometer boost (built 2026-11-17):** control-socket ops `odo-fast` (every `ms`, for `ttl_s`) and `odo-normal`, for a client that wants fresher miles (triplog). Reads happen only while Recording. **Cost:** each odometer capture blocks requests for about 5 s (measured gaps of 5.6 s in the 1 s coolant series), so a boost at 90 s intervals loses about 5 to 6% of the fast series, and at the 30 s minimum about 18%; the gap is a known, marked-by-spacing hole, and `-dbstatus` reports gaps over 2.5 s. Markers of kind `odometer-boost` (written by the loop from a queue, since the socket's goroutine must not touch the store) record `started`, `interval changed` and `ended` with the reason, so the gaps are explained. The boost clears itself after its time, on `odo-normal`, and when a session ends; the default plan and the once-per-session read are untouched.
- **Service (built 2026-11-17):** `install-recorder.sh` installs a systemd user service that runs the recorder while the user is logged in (`--linger` for boot), `Restart=on-failure` every 30 s (exit 1 means another obdx run holds the lock, so it retries until that run ends). It does not replace the cron snapshot and wake service yet: those write `snapshots.jsonl` and `startups.jsonl` for the preventive-info app, and the recorder does not yet produce those rows from the database (built 2026-11-17: a summary of each session is now stored at session end, see "Session summaries" in README.md; the snapshot and cold-start row formats are not produced from it yet).
- **Dev and real data (2026-11-17):** the database folder defaults to `<data folder>/db`; the data folder is `~/.local/share/obdx` for a `build.sh` build and `tools/obdx/devdata` for `go run` (see README.md). The recorder reports the folder it writes to in its status.
- **Not done:** the installers do not send `SIGUSR1` on resume (the gap detection covers it).

### First real recordings, 2026-11-12 evening (`obdx -record`, laptop in the car)

Sources: the printed `-dbstatus` of the first run (home directory database) and the database now kept at `archive/db-2026-11/` (second run). Times are local.

- **First run (21:05 to 21:56):** connected after the Bluetooth fix (the adapter lists `fff1` in two services; the recorder first picked the vendor one and enabled notifications failed). Session 1 21:05:53 to 21:06:11 (adapter 14.6 V: ready), ended by the 30 s rule at 21:06:42; session 2 started at once at 11.3 V (ignition on) and ran on with the hybrid system ready. 302 coolant rows in 293 s; odometer 262,283 miles; no trouble codes; voltage 14.5 V ready [verified: the decoded voltage matches the adapter's own reading].
- **Second run (21:25 on):** bus bursts at 21:27:41 and 21:27:46 (leaving the car), 21:32:41 and 21:33:01 (coming back), 21:33:52 (getting in); session 1 started 21:34:13 at 12.1 V, the voltage reached 14.1 V by 21:34:48 and 14.6 V at 21:35:18; the car moved from 21:35:00. The drive: top speed 71 km/h (44 mph), average 41 km/h, rpm to 3,866, throttle to 82%, load 100% at the peak, coolant 149 to 190 F (65 to 88 C), odometer 262,286 then 262,293 miles.
- **Coverage:** 1,335 coolant rows in about 22.5 minutes of sessions (99%). Three gaps over 2.5 s: two of 5.2 s (the odometer capture at each session start; now moved to 30 s into the session) and one of 18 s at 21:50:58 (the Bluetooth link dropped: `write failed: Not connected`; the user says the laptop lid may have been shut for a second, so a brief suspend is the likely cause, not Bluetooth flakiness). The recorder logged `adapter-lost`, reconnected and began a new session at 21:51:16; the car kept running throughout (run time carried on 933 s to 966 s). Direct reconnect (no 8 s scan) was added afterwards.
- **Unexplained:** session 1's end time (21:51:06) is 8 s after its last coolant reading (21:50:58); not reproduced with the fake car.
- **Not yet seen on the real car:** the 30 s session end after the car is turned off with the recorder still running; the `bus-silent` markers.
- **Laptop power:** idle 10.02 W, recording 9.90 W (see the battery section): not measurable.

### Cold start and a suspend, recorded 2026-11-13 morning (`obdx -record` with marks, database `archive/db-2026-11/`)

Times local. Ambient 46 F (8 C).
- **Marks and wake chain:** `leaving` 07:06:21; bus bursts of 3 to 7 s at 07:06:27, 07:06:45, 07:07:04 and 07:07:09; `door-open` 07:07:11; `acc` 07:07:17 then bus active at 07:07:19 (within one 1.5 s window); a second `acc` 07:07:56 (probably meant IG-ON); session started 07:08:02 with the adapter at 12.2 V; `ready` 07:08:55; voltage 14.6 V at 07:09:02. IG-ON to the first reading took 6 s (the probe waits for the voltage to be at or below 12.25 V and runs at most every 5 s).
- **The cold start, from its first second** (coolant 57 F (14 C), 6 C above ambient, so a true cold start): engine start at about 07:09:10 (run time 23 s at 07:09:33); coolant 79 F (26 C) at 07:10:06, 122 F (50 C) at 07:12:06, 154 F (68 C) at 07:14:06, 174 F (79 C) at 07:16:06, 187 F (86 C) at 07:18:06, then 187 to 190 F (86 to 88 C) with a dip to 180 F (82 C) at 07:32. Hybrid-ECU coolant follows the engine value with a lag of a few seconds. Odometer 262,335 miles (+42 since the evening before). Trouble codes none. The one gap in the fast series is the 5.6 s odometer capture at +30 s, as designed.
- **Suspend and wake (first real test):** the session ended at the last reading (07:37:26); the laptop was in standby for 1 min 8 s; on wake the recorder wrote `resume` (07:38:32, "no tick for 1m6s"), reconnected **directly** at 07:38:33 (no scan), saw the bus at once and started a new session at 07:38:34 (adapter 14.9 V: the car was running). About 2 s from wake to the first reading.
- **Turn-off:** at about 07:55:36 `write failed: Not connected`; the adapter reconnected a second later, the bus was active for 3 s (07:55:39 to 07:55:42), then silent. The link drops when the car is turned off [one observation, so the adapter probably resets for a moment as the car shuts down]. The 30 s silent rule did not run because the lost link ended the session first, at its last reading (07:55:36). No `off` mark was pressed.

## Still open

Where the recorder runs (laptop service or a Pi in the car); how apps find the database path (a config key); the decoder-versioning scheme; whether the system log (`events.jsonl`) moves into the database; compression settings; a size guard when a month passes its limit; and **`modernc.org/sqlite` (pure Go, keeps `CGO_ENABLED=0`) is unverified on arm64 for a Raspberry Pi**.

- **Odometer cadence (2026-11-17):** while recording, the odometer is read 30 s after the session starts, every 10 minutes, and once when the session ends (best effort). Each read blocks other requests for about 5 s, so about 1% of recording time.
