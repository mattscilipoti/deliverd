# TODO: android (phone recorder)

Status: ideas and open items. Each is unscheduled unless it says otherwise. The approved plan is
`/home/vscode/.claude/plans/` (phases 0 to 5); this file holds what falls outside it.

## Laptop experiments once the phone is the recorder

**Why.** We will keep learning about the car's OBD output (new PIDs, the inverter blocks, DTC behaviour, the
experiments in `../EXPERIMENTS.md`). The laptop has the tools for that (`-probe`, `-sweep`, `-hybridlog`,
`-canmap`, coolmon discovery) and a place to put the findings (`../OBD-NOTES.md`), and the phone app should
not grow into an experiment bench. The adapter takes one Bluetooth connection at a time (the 2026-11-16
incident in `../OBD-NOTES.md`), so the phone has to let go before the laptop can connect.

**Proposed steps (to confirm once the phone app exists).**
1. On the phone, press Release adapter. The app writes a marker ("released: laptop experiment") with the
   time, then closes the link and refuses to reconnect. It resumes by itself after a time limit (suggest
   30 minutes, the cap the laptop's `Do` already uses) so a forgotten release cannot end recording for
   good, and a Resume button does the same sooner.
2. On the laptop, confirm the adapter is free (a scan finds it and a connect works), then run the
   experiment with the existing one-shot tools. Per the dev-data rule, `go run` writes to dev data; a real
   run needs the release build, and says so.
3. Save the output as experiment records (JSON lines in `obdx-logs/`, notes in `EXPERIMENTS.md` /
   `OBD-NOTES.md`), as today. Experiments are not recordings.
4. Disconnect the laptop, then press Resume on the phone (it writes a "resumed" marker and wakes the
   recorder).

**Decision proposed: lose the data, mark the gap, do not merge.**
- The phone's gap is known because of the two markers. Analysis already has a place for this: the
  cold-start classifier has a "missed" class and `health/dtc` / summaries work per session. Check that a
  marked release is treated as a known gap and not as a fault or a car that was off (add a test).
- Experiment replies do not go into the common store. They are probes with unusual requests, not the
  sampling plan, so merging them would put non-plan rows next to the plan's rows. They stay in the JSON
  lines files.
- Avoid releasing during a cold start you want to keep: those are the readings the gasket-watch needs most.

**Open question (decide when it comes up): should a normal laptop recording ever be merged?**
If the laptop runs a plain `-record` session (same plan, same schema) while the phone is released, those
readings are real data. Merging is mechanically easy because the key is (channel, ts) and the files are
monthly SQLite: attach the other file and `INSERT OR IGNORE` the rows, renumber the sessions. The hard
part is the derived data: summaries, cold-start classes and rollups are computed on the phone, so merged
sessions would need to go through the same pipeline there. Not worth building until a long laptop
recording is wanted. Until then, a short experiment is a marked gap.

**Needs from the phone app (add to phase 2).**
- Release / Resume with a time limit, each writing a marker (Kotlin closes the link and fails `Connect`
  while released; Go needs only `Mark` and `Wake`, both already in `mobile`).
- The notification shows "released, resumes at HH:MM" so it is visible and cannot be forgotten.
- A phone-side check that the adapter really was released (the connect from the laptop works), shown in
  the Released screen if Android lets us see the connection state.

## Retire the laptop's cron snapshot job and resume service

**Why.** They connect to the adapter on their own (cron every 10 minutes when no recorder holds
`/tmp/obdx.lock`, the resume service when the laptop wakes). With the phone as the recorder they would take
the adapter's one connection whenever the laptop is in Bluetooth range. Their purpose, `snapshots.jsonl` and
`startups.jsonl` for the preventive-info app and cold-start tracking, moves to the phone's database
(session summaries, DTC history, engine starts for the cold-start classes).

**Now (while the phone is being tested or used).** Pause, do not remove: comment out the line marked
`# obdx-snapshot` (`crontab -e`) and disable the resume service (`systemctl --user disable --now
obdx-resume.service`). `../adapter-free.sh` warns about both and prints how to put them back.

**Remove (`../install-cron.sh --remove`, which takes out both) only when all of these hold:**
- The snapshot and cold-start row formats can be produced from the database (`DATA-STORE.md` says they are not
  yet), or their consumers read the database directly (gasket-watch already is planned to).
- `obdx-tui` no longer depends on the jobs' event log for its stats, or reads the replacement.
- The phone's derived data reaches the laptop (the deferred sync, plan phase 5).

**Check first.** `crontab -l | grep obdx-snapshot` on the laptop: whether it is active and how often it runs.

## Miata odometer: find it, or work without it

**Why.** The phone's Miata sessions have no odometer rows. The Prius's source (CAN ID 611) does not exist on the Miata,
and `OBD-NOTES.md` 11.1 records that none of the 22 diagnostic-bus broadcast IDs holds it. Web research (2026-12-03,
same section) found no documented PID and one hypothesis: the cluster is on MS-CAN (OBD pins 3 and 11), which the
VeePeak cannot read.

**Order of work.**
1. **User check (free):** are pins 3 and 11 populated in the Miata's OBD connector? If not, drop the MS-CAN idea.
2. **Fallback in the recorder (no hardware). Built 2026-12-03, not yet run on the Miata; what is left is a consumer that adds the
   distance since a typed anchor to it to show an estimated odometer, and an anchor for the laptop recorder (`-ctl`):**
   - Add a channel for PID `0131` (distance since codes cleared; the Miata advertises it) to the registry, its decoder
     and the Miata plan, once per session. It is not the odometer and resets when codes are cleared, so it is stored as
     its own channel and never labelled "odometer".
   - Session summaries: when a session has no odometer reads, give `miles` from the speed channel integrated over time
     (km/h x seconds between readings, gaps over 5 s skipped), marked as estimated, with the source shown next to the
     number. The 2026-12-02 check was 4.85 mi against +5 on the dash.
   - An odometer anchor the user types in (value and date) per vehicle, so mileage-based reminders can be projected
     from it. The anchor is the user's reading, not a recorded one.
3. **Only if pins 3 and 11 are populated:** try an MS-CAN capture with a switch adapter and FORScan on the laptop
   (an experiment, so it follows "Laptop experiments" above: the phone releases the adapter first), then decide whether
   the phone ever needs a second adapter.

**Not worth doing.** More guessing at Mazda mode 22 on 7E0 (the probes found nothing), and reading the dash by camera.


## Buick Encore and Elantra odometer: find it, or work without it

**Why.** Neither car's odometer is found. Buick (2018 Encore): two parked canmaps (`buick-canmap-1.log` dash 64958,
`buick-canmap-2.log` dash 64962) were searched as miles, km, tenths and hundredths with tolerance windows, plus a
"rose by about 4 mi" test on steady IDs (2026-12-14). Nothing matched, so it is very probably not broadcast on the
diagnostic bus while parked. `OBD-NOTES.md` 11.2 and 11.4 hold the details. The Buick answers service 22 two-byte
DIDs (`22000D`, `22002F` verified), but OBDb's Buick-Encore list has no odometer.

**Options (unscheduled; the first needs a drive, the rest are free).**
1. **Buick, capture while driving:** run `-canmap` (or `-listen`) with the car moving, then repeat the 4-mile delta
   test. Some modules only send mileage when the car moves.
2. **Buick, probe other module addresses with service 22** (cluster and body module). A long shot: there is no known
   target address or DID.
3. **Elantra, test OBDb's lead:** interactive `:init`, `ATSH7C6`, `22B002` (km at bit offset 48, miles at 72, 24 bits
   each; the signal set may be for a newer generation). Needs the car; save the session with `tee`.
4. **Prius v, test OBDb's lead:** `22 0103` on address 700 (also 701/747). If any of 2 to 4 works, allow service 22 in
   `recorder.checkRequest` and `elm.ReadOnly` (read-only, per-vehicle dialect) and add a service 22 read channel.
5. **Fallbacks already built, use them if nothing is found:** `dist_cleared` (`0131`), speed-integrated miles
   (marked estimated) and the typed dash reading as an anchor (see the Miata section above). The odometer stays blank
   rather than guessed.

**Mazda 3 (2011), added 2026-12-15.** Same situation as the Miata: canmap searched, nothing; OBDb's service 22 odometer DIDs
(`F817`, `DD01`, `F4A6`) are refused on 7E0 (`OBD-NOTES.md` 11.6). The parked delta test (191007 to 191015) also found nothing. A capture while driving (191023 to 191030) found nothing either, so the search is closed: the fallbacks above only (`dist_cleared` is `0131`: 11,455 km on this car).
