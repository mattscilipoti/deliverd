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
