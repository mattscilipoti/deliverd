# obdx

A small Linux tool that talks to a VeePeak OBDCheck BLE+ adapter (an ELM327 clone) plugged into a 2013 Prius v. It does two jobs:

1. **Explore the car** to find out what data it exposes. That work found the odometer, which is not available through any normal OBD request.
2. **Log vehicle snapshots on a schedule** (odometer, coolant temperature, rpm, trouble codes, and a few other readings) so another app can watch for slow-developing problems, such as the Gen 3 Prius head gasket issue (rising coolant temperature over weeks, misfires).

What we have learned about reading the car, and which sources helped, is in [OBD-NOTES.md](OBD-NOTES.md). This file covers how to use the tool.

## Temperature units

Temperatures shown to people list the user's primary unit first, then the other in parentheses, for example `190 F (88 C)`. Where space is tight (chart axes, sparkline ranges, the dashboard's intake-air and ambient line) only the primary unit is shown.

The primary unit is a setting. It defaults to **Fahrenheit** and is changed in `~/.config/obdx/config.json` (the folder is `$XDG_CONFIG_HOME/obdx` if that is set):

```json
{"temp_unit": "C"}
```

Accepted values are `F`, `C`, `fahrenheit` and `celsius` in any case. A missing file, a missing `temp_unit`, or an unknown value gives Fahrenheit (an unknown value also prints a warning). It applies to `coolmon` (dashboard, trip graph, rates and changes, the Limits text, alerts and the report) and to the lines `obdx` prints and logs about coolant and ambient temperature.

What does **not** change with the setting:
- **Data files stay in Celsius** (`coolant_c`, `ambient_c`, `start_coolant_c` and so on in the JSONL files), because other programs read them.
- **Flags keep their units:** `-minc` and `-endc` are Celsius; coolmon's `-watch`, `-caution`, `-high` and `-urgent` are Fahrenheit per minute. Their displayed values follow the setting.
- The Toyota reference values (167, 176, 212 and 221 F) are defined in Fahrenheit and shown in both units.

## Sample-rate settings (for the planned recorder)

`obdx -showconfig` prints the settings in effect, the plan's request budget and every channel the recorder knows. The plan has three categories, set under `sampling` in `~/.config/obdx/config.json`; the defaults are the agreed plan and need no file:

```json
{"sampling": {
  "fast":    {"interval_s": 1,  "channels": ["coolant", "rpm", "speed", "load", "throttle"]},
  "slow":    {"interval_s": 30, "channels": ["ambient", "voltage", "intake_air", "run_time", "coolant_hybrid", "hv_2101", "hv_2161", "hv_2162", "hv_2170", "hv_2171", "hv_2174", "hv_2175"]},
  "session": {"channels": ["odometer", "dtc_stored", "dtc_pending", "dtc_permanent"]}
}}
```

Any key you give replaces the default for that key only (for example `{"sampling": {"slow": {"interval_s": 20}}}`); an empty `channels` list switches a category off. A mistake in the file (unknown channel, a channel in two categories, an interval under 0.5 s) prints a warning and the defaults are used. The recorder itself is not built yet; see `DATA-STORE.md` for the design, sizing and open questions.

## Where things run

- **Build** in the devcontainer: `tools/obdx/build.sh` writes `dist/obdx-linux-amd64` (the tool) and `dist/obdx-tui-linux-amd64` (the dashboard), both static with no cgo. Use `arm64` as an argument for ARM.
- **Run** on the host laptop. The container has no Bluetooth. The adapter accepts only one BLE connection at a time, so close any phone app first.
- The car must be awake (ignition ON or READY) for the adapter to answer. The odometer and other data come from the car's CAN bus.

## Scheduled checks

`install-cron.sh` puts one cron entry on the host that runs `obdx -snapshot -quiet` every 10 minutes. Each run takes about 17 seconds and exits silently when the adapter is out of range. The script itself decides whether a run is worth recording, so cron can fire often.

| Check | When it records a row | Purpose |
|---|---|---|
| **Cron attempt** | Every 10 minutes (`--every` changes this) | Gives the checks below a chance to catch the car running. Silent when the car is away. |
| **warm-sample** | Up to 4 a day, at least 60 minutes apart, with the engine running, coolant at or above 158 F (70 C), and 300 s or more of engine run time | The coolant-temperature trend. Several samples a day land in different load bands. Load, speed, ambient temperature and rpm are kept so the other app can compare like with like. Older rows call this `daily-warm`. |
| **weekly** | If the newest row is 7 or more days old and the odometer was read | Mileage history for maintenance reminders, even in weeks when the engine never reached the warm threshold. |
| **dtc-change** | When the stored trouble codes differ from the newest row's | Catches misfire codes (P0300 to P0304) and other new codes soon after they appear. |
| **forced** | When you run `-snapshot -force` | A manual reading on demand. Ignores all rules. |

Every row includes the odometer (read from broadcast CAN ID 611, in miles) and the stored and pending trouble codes.

The 158 F (70 C) and 300 s thresholds are guesses. Tune them with `-minc` (a Celsius value) and `-minrun` after a few days of real data. `-maxwarm` (default 4) and `-warmgap` (default 60 minutes) control the sampling spread.

## Manual use

From the repo root, on the host:

| Command | What it does |
|---|---|
| `dist/obdx-linux-amd64 -snapshot -force` | Reads everything and always saves a row. |
| `dist/obdx-linux-amd64 -odo` | Prints the odometer only. |
| `flock /tmp/obdx.lock dist/obdx-linux-amd64 -startup` | Cold-start tracker. Run it just before starting the car (see below). |
| `dist/obdx-linux-amd64` | Interactive prompt for raw ELM327 commands (`:init`, `:hdr <id>`, `:quit`). |

Add `-quiet` to shorten output to one timestamped result line. Add `-file PATH` to change where rows are saved.

## Cold-start tracking (manual)

Cold starts are where a developing coolant or head-gasket problem tends to show first, and cron only catches whatever moment a run happens to land on. `-startup` is a manual tracker for that moment.

1. Run it with the car off, just before you start it. It waits up to 10 minutes (`-wait`) for the engine ECU to wake.
2. When the car answers, it logs a point every 10 seconds (`-every`) through warm-up: coolant (both ECUs), rpm, engine run time, load, speed, ambient temperature and voltage. The odometer is read once, in the first point.
3. It stops when coolant reaches 185 F (85 C) (`-endc`, a Celsius value), after 15 minutes of logging (`-maxmin`), or if the car stops answering for about two minutes.
4. It ends with a summary row: starting coolant, whether it was a true cold start (within 14 F (8 C) of ambient), and the seconds taken to reach 158 F (70 C) and 176 F (80 C).

Use `flock /tmp/obdx.lock` in front of the command, as in the table above. It makes the cron job skip its runs while the tracker holds the adapter. Rows go to `~/.local/share/obdx/startups.jsonl` (change with `-file`). Rows are marked `startup-point` or `startup-summary` and share a `session` id. A slower-than-usual climb to 158 F (70 C) at a similar ambient temperature is the kind of change the other app should look for.

## Cold-start tracking on laptop wake

`install-cron.sh` installs this service for you (use `--no-wake` to skip it). `install-wake.sh` is the same thing on its own. It installs a systemd service on the host that runs `obdx -startup -quiet -coldonly` every time the laptop resumes from suspend or hibernate. Opening the laptop in the car is the natural moment to catch a cold start.

- **No adapter in range** (laptop opened at home): it scans for about 8 seconds and exits silently.
- **Car already warm** (laptop opened mid-drive): it sees coolant well above ambient and logs nothing. `-coldonly` only records a true cold start, which is coolant within 14 F (8 C) of ambient. Cron still covers warm samples.
- **Cold car, adapter in range:** it waits up to 5 minutes (`--wait`) for you to start the car, then tracks warm-up as described above.
- **Two quick wakes:** the second run gives up after a minute, because the first holds the adapter.
- It needs sudo, because user services cannot hook the suspend target. Output goes to the journal: `journalctl -u obdx-resume --since today`. Remove it with `install-wake.sh --remove`.
- It only fires on resume. A laptop that stays awake is covered by the 10-minute cron job, not by this.
- **Run history:** each wake run also appends timestamped lines to `~/.local/share/obdx/startup-runs.log` (turn off with `--no-runlog`). Every run starts with `RUN begin` and ends with one `RESULT` line: `no-adapter`, `connect-failed`, `never-answered`, `skipped-not-cold`, `success` or `error`, each with the numbers behind it. It is meant for the first few days, to explain why a given wake produced no data. For a manual run, add `-runlog FILE`.
- Status: the installer's output is checked with `--dry-run`. The service has not been tried on the laptop yet.

## System dashboard (`obdx-tui`)

A terminal dashboard about the tool itself, not the car: which features are in use, since when, when each last ran, how runs ended, and how that trends. From the repo root on the host: `dist/obdx-tui-linux-amd64` (add `-summary` for a plain-text report, `-days N` for the trend length, `-dir` for another data folder, `-db` for the recorder's database folder, default `<dir>/db`).

| Tab | Shows |
|---|---|
| **1 Overview** | One row per feature (snapshot logger, cold-start tracker, odometer reader, exploration, and the cron and wake triggers beneath them): when adopted (install date, or first run if no install was logged), last run, last result, and counts of runs, ok, skipped, no-adapter, no-car, failed and OK%. Below it, system totals: rows and sessions produced, last run that wrote data, how often scheduled runs saw the adapter, first-try connect reliability and retries, signal strength (average dBm of runs that connected versus runs whose connection attempts all failed), average run time, longest gap. |
| **2 Trends** | Runs per day for the last 14 days (ok, nothing to do, failed), a time-of-day profile of when runs happen and when the adapter is in range, and coverage gaps of more than 30 minutes between scheduled runs in the last 7 days. |
| **3 Events** | The event log, newest first, filterable (`f`): all, not ok, failures, cron, wake, manual. Shows each run's connect tries and the adapter's signal strength (dBm; closer to 0 is stronger). |
| **4 Setup** | Whether the cron entry and the wake service are installed and enabled, the install and remove history, and the size, line count and age of each data file. |
| **5 Run** | Force a run of any process from here: snapshot now (forced), snapshot as cron would (rules apply), cold-start tracker (manual), cold-start as the wake service would run it (cold starts only), and the odometer read. Output streams live, and the result also appears in the Events tab. |

Keys: `1`-`5` or `tab` switch tabs, `r` refresh, `j`/`k` scroll (or choose a process on the Run tab), `enter` run the chosen process, `esc` cancel a running one, `f` filter events, `q` quit (it cancels a running process first). It refreshes itself every 5 seconds.

**Recorder tab (6).** Whether the recorder is running, its state, session time, adapter voltage, an odometer boost in progress (interval and time left), the newest value of each main channel (from the recorder while it runs, else the newest stored rows), the latest sessions and markers, and the database's size. It asks the recorder over the control socket and reads the database read only, refreshing every 5 s; with the recorder stopped it still shows what was stored. Runs that borrowed the recorder's adapter carry "via the recorder" in their event detail.

The Run tab starts the real `obdx` binary, found beside the dashboard (`obdx-tui-linux-amd64` finds `obdx-linux-amd64`), else on `PATH`, else given with `-obdx PATH`. Runs use the dashboard's data folder. They go through `flock /tmp/obdx.lock`, the same lock cron and the wake service use, so a forced run waits up to a minute for the adapter instead of fighting for it, and cron skips while a forced run holds it. Runs started here are recorded as `manual`. The cold-start tracker waits for the car, so start the car after you press enter.

### Where the dashboard's numbers come from

- **`events.jsonl`** in `~/.local/share/obdx/`: every `obdx` run appends one line (feature, trigger `cron`/`wake`/`manual`, result, detail, duration, connect tries, adapter signal strength, rows written, build time). The installers add `install` and `remove` lines. Results: `ok`, `skipped`, `no-adapter`, `no-car`, `connect-failed`, `error`. Skipped, no-adapter and no-car are normal (nothing to do or nobody there). Only connect-failed and error count as failures. Use `-events off` to disable it for one run.
- **`cron.log`**: runs from before `events.jsonl` existed are imported from it (marked with `*` in the Events tab), so the trends start from the first cron run rather than from today.
- **`snapshots.jsonl`, `startups.jsonl`**: counted for the "produced so far" totals.
- Scheduled runs only count as `cron` or `wake` once the installed entries carry the new `-trigger` flag, so **reinstall once** after rebuilding (`tools/obdx/install-cron.sh`). Until then they are counted as manual.

## Output

- Rows are appended to `~/.local/share/obdx/snapshots.jsonl`, one JSON object per line. The field list is in section 8 of [OBD-NOTES.md](OBD-NOTES.md).
- Cron output goes to `cron.log` in the same folder, with a timestamp on each line. A line means something happened (row written, run skipped by the rules, or an error). Runs with no adapter in range write nothing.
- View rows with `tail -1 ~/.local/share/obdx/snapshots.jsonl`, or `jq . ~/.local/share/obdx/snapshots.jsonl`.

## Setup on the host

1. Build in the container: `tools/obdx/build.sh`.
2. Preview what will be installed: `tools/obdx/install-cron.sh --dry-run`.
3. Install it: `tools/obdx/install-cron.sh`. This sets up both the cron entry and the wake service (it asks for sudo for the wake service). Skip the wake service with `--no-wake`, and remove everything with `--remove`. The default binary location is `~/develop/clients/GreatEnough/deliverd/dist`.

Running `install-cron.sh` again is safe. It replaces only its own entries. `install-wake.sh` also works on its own.

## Checking a used car (`obdx -check`)

A one-shot, read-only look at a car you might buy; nothing is cleared or written to the car. Ignition ON, engine off is enough.

```
obdx -check -vehicle prius-v -note "listing 1234, dash odometer 98,000"
```

It prints a report and appends one JSON line to `<data folder>/carchecks.jsonl` (`-file` changes it): VIN with its check digit, the warning lamp, stored / pending / permanent trouble codes per ECU (multi-frame lists included), the readiness monitors (which self-tests have not run), how long ago the codes were cleared (distance, engine minutes, warm-ups, distance driven with the lamp on), the car's own odometer (Prius only), and coolant, ambient, battery volts and rpm for context. An ECU that did not answer a list shows "no reply", never "none". It states facts and worth-a-look items, not a verdict. The same code (`carcheck/`) runs behind the phone's **Check car** button, which keeps its results in the app's `files/checks/carchecks.jsonl`.

Status: decoding is unit-tested on made-up replies; only the "no codes" reply and the Prius VIN reply have been seen on a real car, so the first real code list and the clear-history PIDs (01 31, 01 4E, 01 30, 01 21) are [unverified]. The check writes no database, and its JSON line carries the VIN, so a candidate is told apart from your own car by that. (There used to be a `prius-v-used` dialect for this; a car being looked at is a vehicle, not a dialect. To record one on the laptop, give `-dbdir` its own folder so the rows stay apart from your own car's.)

## Exploration modes

These were used to find the odometer and are kept for finding more data.

| Flag | What it does |
|---|---|
| `-probe` | Full survey: init, standard PID chain, VIN, candidate ECUs. |
| `-scan` | Tries every request ID from 700 to 7F7 and lists which ECUs answer. |
| `-sweep [-hdrs a,b] [-svc 22]` | Sweeps service IDs `00` to `FF` on the chosen ECUs. |
| `-session` | Tries diagnostic sessions on the meter ECU. |
| `-listen` | Passive capture of broadcast CAN frames (cut short on a busy bus). |
| `-canmap` | Maps all active broadcast CAN IDs with filtered captures. |
| `-hybridlog [-rounds N] [-every S] [-note TEXT] [-file PATH]` | Read-only time series of every service-21 block that answered on the hybrid ECU (7E2) and the engine ECU (7E0), plus coolant from both ECUs, rpm, speed, load, throttle, run time, voltage and ambient. Used to find where hybrid-system temperatures are. See `OBD-NOTES.md` section 9. |

Each writes its log to the file given by `-o`, and **overwrites an existing log**, so give every run its own name. Logs contain the car's VIN. Do not publish them.

## Status

- The odometer decode (CAN ID 611, bytes 5 to 7, miles) is confirmed against the dash, and the value rose by 2 miles after a drive.
- The snapshot logger's parsing and rules are unit-tested. Real rows from the car (2026-11-08 and 2026-11-09, including a daily-warm row at 190 F (88 C)) decode sensibly. The DTC decoding has only been seen with no codes.
- The cold-start tracker is written and builds, but has not been run on the car yet.
- The system log and `obdx-tui` are unit-tested (aggregation, each tab, empty data, and the Run tab's run, cancel and failure handling using a fake `obdx`) and were exercised end to end with sample data. They have not run against real scheduled runs yet.
- Misfire counts (mode 06) are not read yet.


## The recorder (`obdx -record`)

The recorder is the one process meant to talk to the adapter. While the car is awake it reads the sampling plan (`obdx -showconfig` shows it) and writes raw and decoded readings to a monthly SQLite file under `~/.local/share/obdx/db/` (`-dbdir` changes it). While the car sleeps it only listens. Design and numbers: [DATA-STORE.md](DATA-STORE.md).

```
obdx -record            run until Ctrl-C (one status line per state change)
obdx -record -plain     the same without the screen (one log line per state change); used automatically when there is no terminal
obdx -dbstatus          what has been stored this month: sessions, rows per channel, newest values, markers (safe while it runs)
kill -USR1 <pid>        look for the car now (the pid is in ~/.local/share/obdx/db/recorder.pid)
```

It holds `/tmp/obdx.lock` while it runs, so the cron snapshot and the wake job stand down. The one-shot tools no longer need it stopped: see "The control socket" below. `power-check.sh` measures the laptop's battery draw with and without it.

**The live screen.** On a terminal, `obdx -record` shows the state (searching, listening, recording), the session time, the newest value of each channel, the adapter voltage, and the log, newest first. Press a number key at each step of a test and the time is saved in the database as a `mark` marker: `1` door, `2` ACC, `3` IG-ON, `4` READY, `5` off, `6` leaving, `7` returning; the space bar saves a plain mark; `w` looks for the adapter now (skipping the search back-off, same as `SIGUSR1`; a mark, a wake or a borrowed turn also ends a long back-off wait at once); `q` stops the recorder. A phone app that is still connected to the adapter keeps the recorder from connecting: close the app first, then press `w`. `-dbstatus` lists the marks with the other markers, and they can be compared with the bus activity, voltage and readings.

**The control socket.** The recorder listens on `<dbdir>/obdx.sock` (mode 0600). While it runs, `-probe`, `-sweep`, `-scan`, `-session`, `-listen`, `-canmap`, `-odo`, `-hybridlog` and the interactive prompt find it by themselves and borrow its adapter instead of connecting: they print "The recorder is running: borrowing its adapter", the recorder pauses (a `paused` marker with the tool's name, a `resumed` marker afterwards, no catching up), and `obdx-tui` runs skip the lock wait. Pass `-direct` to connect yourself anyway. With no recorder they connect directly, as before.

- Only read-only requests are forwarded (services 01, 02, 03, 07, 09, 0A, 19, 1A, 21, 22) and AT settings that do not reset the adapter; clear-codes, session control, writes and `ATZ`, `ATSP`, `ATPP` and the like are refused.
- A turn ends when the tool finishes, hangs up (Ctrl-C) or after 30 minutes, and the recorder then resumes. A second tool waits its turn.
- `-capabilities`, `-buswatch`, `-snapshot` and `-startup` are refused while a recorder runs: they measure the adapter or the quiet bus, which the recorder would disturb.
- `obdx -ctl wake` (look for the car now), `obdx -ctl status` (JSON) and `obdx -ctl mark:<label>` (save a mark) talk to the recorder without a turn.

**Inverter temperatures (decoded since 2026-11-16).** The recorder stores the hybrid-ECU blocks raw, and also decodes the verified bytes into five channels you can query like any other: `mg1_inv` and `mg1_inv_max` (block 2170, bytes 0 and 2), `mg2_inv` and `mg2_inv_max` (block 2171, bytes 0 and 2), `inv_coolant` (block 2175, last byte); each is the byte minus 40, in C. The `_max` values are the largest the car has seen (they climb during a drive and fall when it resets). The boost converter (block 2174) and blocks 2161 and 2162 are not settled and stay raw. Data recorded before the decoder existed is filled in from its raw rows with `obdx -redecode mg1_inv,mg1_inv_max,mg2_inv,mg2_inv_max,inv_coolant -dbdir <dir>` (stop the recorder first). `-dbstatus` lists the new channels with their newest value.
- `odo-fast` and `odo-normal` (for a program that wants fresher miles, such as triplog): `{"op":"odo-fast","ms":90000,"ttl_s":1800}` makes the recorder read the odometer every `ms` for `ttl_s` seconds, answered with `{"ok":true}`; `{"op":"odo-normal"}` ends it at once. `ms` must be at least 30000 and `ttl_s` from 1 to 7200 (otherwise `{"ok":false,"err":"..."}`). Sending `odo-fast` again replaces both values, so a client can renew it as a heartbeat; the boost also ends by itself when the time runs out and when the session ends (send it again for the next one). Reads happen only while the recorder is recording, never in the first 30 s of a session (the session's own read comes first and counts as the last read), and the first boosted read comes at the next pass when the last read is older than `ms`. The default plan is unchanged. Each read blocks requests for about 5 s, which shows as a gap in the 1 s series (see DATA-STORE.md); the database gets an `odometer-boost` marker when a boost starts, changes interval or ends (renewals at the same interval write nothing). `-ctl status` shows `Boosted`, `BoostEvery` (nanoseconds) and `BoostUntil`. The log says "odometer boost started", "interval changed" and "ended" (renewals at the same interval are not logged).

**Running the recorder as a service.** `tools/obdx/install-recorder.sh` installs `obdx -record -plain -trigger service` as a systemd *user* service (`obdx-recorder`; no sudo needed), starts it, and records the install in the system log. Options: `--dir` (where `obdx-linux-amd64` is; default `~/develop/clients/GreatEnough/deliverd/dist`), `--dbdir` (the database folder; default `~/.local/share/obdx/db`, so pass `--dbdir obdx-logs/db` to keep using the development data), `--linger` (also start at boot without a login; asks for sudo), `--dry-run` (print the unit, change nothing) and `--remove`.

- **Changing the database folder later** (for example from `obdx-logs/db` to the default `~/.local/share/obdx/db`): run the installer again with the new `--dbdir` (or none for the default). It replaces the unit file and restarts the service, so the change takes effect at once:

  ```
  tools/obdx/install-recorder.sh
  ```

  The old folder is left as it is, and the new one starts empty. To carry the old data over, stop the service first so the files are closed, copy the monthly files into an empty new folder, then reinstall (a month that exists in both places would be overwritten):

  ```
  systemctl --user stop obdx-recorder
  mkdir -p ~/.local/share/obdx/db
  cp obdx-logs/db/obdx-*.db ~/.local/share/obdx/db/
  tools/obdx/install-recorder.sh
  ```

  Then check it with `obdx -dbstatus` (no `-dbdir` needed any more; with the default folder `-dbdir`, `-ctl` and `obdx-tui -db` can all be left out). While the service uses `obdx-logs/db`, give `-dbdir obdx-logs/db` to `-dbstatus`, `-ctl`, `-redecode` and `-hybridlog` run through the recorder, and `-db obdx-logs/db` to `obdx-tui`, so they find it.
- It runs whenever you are logged in and restarts if it dies. It handles laptop sleep and wake by itself.
- **After rebuilding**, restart it to pick up the new program: `systemctl --user restart obdx-recorder`.
- Logs: `journalctl --user -u obdx-recorder --since today`. Status: `systemctl --user status obdx-recorder`, or tab 6 of `obdx-tui`.
- **The live screen needs the service stopped**: `systemctl --user stop obdx-recorder`, then `obdx -record`, then `systemctl --user start obdx-recorder` afterwards. While you run the screen by hand, a still-running service would just fail to get the lock and try again every 30 s, so it takes over again by itself when you quit; stopping it first avoids the noise. Marks can also be saved without the screen: `obdx -ctl mark:<label>`.
- The existing cron snapshot and wake service are not touched. They stand down while the recorder holds `/tmp/obdx.lock`. Do not remove them until the recorder also produces what they produce (see DATA-STORE.md).
- `obdx-tui` shows the service in the Setup tab and counts service runs separately ("as a service") in the Recorder row. A service run is one long run that is written to the system log when it ends.

## Development data and real data

A program built by `build.sh` (what lands in `dist/`, and what the service and cron run) uses the **real** data folder, `~/.local/share/obdx`. Anything else (`go run .`, `go test`, a plain `go build`) uses **development** data in `tools/obdx/devdata/`, which is gitignored and disposable, so working on the code never touches the real records. This covers `obdx`, `obdx-tui` and `coolmon`, and everything under the folder: `events.jsonl`, `snapshots.jsonl`, `startups.jsonl`, `db/` (the recorder's database) and `coolmon/`.

- A development run says so on stderr: `DEV data: /…/tools/obdx/devdata (-prod for the real data)`, and `obdx-tui` adds `DEV` to its title.
- `-prod` uses the real folder even from `go run`; `-dev` uses the development folder even from a release build. The environment variable `OBDX_DIR` names a folder for either mode. An explicit `-dbdir`, `-dir`, `-events` or `-file` always wins.
- The recorder's database folder is `<data folder>/db`, so `go run . -record` records into `tools/obdx/devdata/db`, and the same command from `dist/` records into `~/.local/share/obdx/db`. The control socket (`obdx.sock`) lives in that folder, so `-ctl`, `-dbstatus` and borrowed runs find the recorder for the folder they resolve to. To talk to the service from `go run`, add `-prod`.
- The experiment logs (`obdx-logs/` in the folder you run from) are separate from all of this.
- The folder a recorder writes to is reported: the live screen shows `recording to …`, `obdx -ctl status` has `DBDir`, and tab 6 of `obdx-tui` shows it and warns when it is reading a different one. `obdx -dbstatus` prints the full path of the file it read.
- The first week's database (2026-11-12 to 2026-11-16, the evidence behind `OBD-NOTES.md`) is kept at `tools/obdx/archive/db-2026-11/obdx-2026-11.db`, not in `devdata/`, because it cannot be recorded again. **It is not in git** (`archive/` is gitignored: the readings show when the car was driven, so it is kept off GitHub); keep a copy of it somewhere else too, since this is the only one. Treat it as read-only; to work on it, copy it into `devdata/db/` first.


## Session summaries

When a session ends (the engine ECU goes quiet), the recorder computes one row of totals and stores it in the `summaries` table of that month's database file: start, end, duration; odometer at the first and last read and the miles between them; coolant at the start, the maximum and at the end; ambient; the largest MG1 and MG2 inverter temperatures and inverter coolant; the highest rpm and speed; the lowest voltage; engine starts; the most stored and pending trouble codes seen; and how many fast coolant samples back the numbers. It also carries the hybrid-ECU coolant (maximum and end), seconds with coolant at 70 C or more (`warm_s`), engine run time at the first and last reading, load (maximum and average), and the trouble codes themselves (stored, pending, permanent) as found by the session's last check: `null` when never checked, `[]` when checked and clean. `dtc_stored_changed` says whether the stored codes differ from the previous session's, which replaces the old snapshot's `dtc-change` rule. A value the session never measured is left out, never zero. The code is in `summary/`; the recorder never stops for a failed summary, it logs it.

`obdx -summaries 10` prints the last 10 sessions as a table (newest first). It recomputes from the readings, so it also covers sessions recorded before summaries existed, and an open session is summarised up to now.

Read these as given:
- **Engine starts** counts every rpm 0 to above 0, so mid-drive hybrid restarts are included. It is not a cold-start count (the cold-start protocol in COLDSTART.md decides that). A session marked "joined mid-drive" began with the engine already running, so its count is low.
- **Cars whose odometer cannot be read** (the Miata): `miles_from_speed` is the speed channel integrated over time (gaps over 5 s are not counted; `speed_covered_s` is the seconds it counted) and `dist_cleared_delta_km` is the change in the car's "distance since codes cleared" (PID 0131, channel `dist_cleared`) inside the session. Neither is the odometer, and both are written for every car that has the readings, so on a car with an odometer they are a cross-check of `miles`.
- **Miles** needs two odometer reads in the session. The recorder reads the odometer 30 s after a session starts, then every 10 minutes while recording (`OdometerEvery`; a boost from triplog can make it faster, never slower), and tries once more when the session ends. If the car is already silent by then, or the link dropped, the summary uses the newest value stored earlier. A session shorter than the first 10-minute read has only the start value, so no miles.
- Summaries are not yet written to `snapshots.jsonl` or `startups.jsonl`, so cron and the wake service still do that. Replacing them is the next step. The preventive-info app is meant to read the database (these rows, or the readings), never the adapter.

## Sleep lock

The laptop used to suspend from inactivity in the middle of a drive, which drops the adapter and ends the record. While a session is open (from "session started" to "session ended", or a lost adapter), the recorder holds a systemd-logind inhibitor lock that blocks suspend and idle-suspend. It runs `systemd-inhibit --what=sleep:idle ... cat` as a child; the lock lasts while that child lives, and the child ends when the recorder releases it or dies, so a crash can never leave the laptop unable to sleep.

- Searching and listening hold **no** lock, so a parked laptop with no car nearby sleeps normally. The catch: a laptop that suspended before the car woke up cannot catch the start, which is what the wake service (or opening the lid) is for.
- Closing the lid is a separate setting (`HandleLidSwitch` in logind) and is not blocked.
- Check it: `systemd-inhibit --list` shows a "obdx ... recording a drive" line during a session. The live screen and the log say "sleep lock held" and "sleep lock released".
- If the lock cannot be taken, the recorder writes a `sleep-lock-failed` marker with the reason and keeps recording.
- `-no-sleep-lock` turns it off. It is also off when `systemd-inhibit` is not installed.
- A long idle session (car parked, ignition on) keeps the laptop awake until the engine ECU goes quiet, about 30 s after the car shuts down.
