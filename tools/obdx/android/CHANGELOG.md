# obdx on Android: change log

History, newest at the bottom, moved out of the README on 2026-12-11. It is a record of what was built and found
when, not of how the app works now (some entries are superseded: for example the 5-minute hold-off and the profile
words). For how it works now, read `README.md`; for the plan, `PLAN.md`; for the code's own history, `git log`.

2026-12-02: verified on the Pixel 10 (user report): the debug APK installs, the simulated car runs through the
real recorder, a session starts and readings update on screen. So the Go core, modernc sqlite on Android
arm64 and the foreground service work. Not yet verified: the database file contents on the phone (pull and
open with the laptop's reader), a long screen-off run, and BLE with the real adapter (BleLink and
BleTransport have only been compiled). Not built yet: CompanionDeviceManager presence, Release/Resume,
settings; those are phase 2 of the plan.

2026-12-02, later: correction. The runs of the night of 12-01 were the simulated car (the "Simulate car" box was
still ticked from an earlier run); they are in `files/db-sim`, with the simulator's odometer 61234. The first real
run against a car and the VeePeak is 2026-12-02 15:43 UTC (`files/db`), in the user's Miata, not the Prius v: the BLE
link works and records. To keep
that from happening again, a red SIMULATED banner shows while the simulated car runs, and the box is cleared
whenever the recorder stops (in the screen and in the service), so each simulated run is ticked on purpose.
The Miata runs have no odometer, ambient or hybrid-ECU rows, which is expected: the odometer frame (ID 611) and the
hybrid blocks are Toyota/Prius only. The Miata's odometer reads 26866 (user, 2026-12-02), for reference. Those rows
in `files/db` are Miata data, not the Prius's; keep them apart from the Prius's (see the vehicles file in `common`).

2026-12-02, vehicles: the logger now has a Vehicle chooser (the `profile` ids, from `Mobile.vehicles()`). The choice sets the
adapter start-up, the voltage thresholds and the channel plan, and the database folder: `files/db` for the default
(prius-v), `files/db-<id>` for the others (for example `db-mazda-nc`), and `db-sim` for the simulated car. One folder per
car, as on the laptop. The chooser is locked while the recorder runs. The Miata rows recorded on 2026-12-02 before this
change are in `files/db`; move them with the recorder stopped: `adb shell run-as obdx.logger mv files/db files/db-mazda-nc`.

2026-12-02, used-car check: the vehicle chooser has "Prius v being checked (used car, own database)" (`prius-v-used`, folder
`db-prius-v-used`): same plan as the Prius v, kept apart from your own car's rows. A **Check car** button runs the
one-shot check (`../carcheck`: VIN, lamp, trouble codes, readiness monitors, clear history) and shows the report; the
JSON line goes to `files/checks/carchecks.jsonl`. It needs the recorder stopped (one adapter connection). It builds and
the Go side is tested; not yet run on the phone or a real car.

2026-12-03, odometer fallback: for a car whose odometer cannot be read, session summaries carry `miles_from_speed` and
`dist_cleared_delta_km` (PID 0131, in the Miata plan), and the screen has a "Type odometer (from the dash)" button that saves
the typed value as a marker. Built and tested in Go (summary, decode, sim, mobile); not yet run on the Miata.

2026-12-03, screen: one Start/Stop button (green "Start recording", red "Stop recording"), and a big bar at the top: grey
"NOT RECORDING", amber "ON: waiting for the car (not recording yet)" while watching or searching, green "RECORDING m:ss" while a
session is open, red when the last start failed. The notification says "RECORDING" only when readings are being stored.

2026-12-03, vehicles: `prius-v-2012` ("2012 Toyota Prius v (bought 2026-12-03, own database)", folder `db-prius-v-2012`) is in the
chooser. It is derived from the 2013 `prius-v` profile (same plan), nothing verified on it yet: see OBD-NOTES.md 11.3 for the
first-connection checklist.

### Keeping the phone current (2026-12-03)
The Go core is compiled into the APK, so a change to the obdx Go source does nothing on the phone until the app is rebuilt and
reinstalled. Three things keep that from going unnoticed:
- **No stale core at build time.** `./gradlew :logger:assembleDebug` runs the `buildCore` task first, which rebuilds
  `logger/libs/obdx-core.aar` when one of the Go files the core is built from changed (the obdx packages `./mobile` imports for
  android/arm64, plus go.mod and go.sum; `core-stamp.sh --files` lists them). A change elsewhere (coolmon, the terminal screens) does
  not rebuild it. `build-core.sh` is still there to rebuild the core alone.
- **A stamp you can see.** The core carries `src <hash>, commit <commit>[+dirty], built <time>` (`mobile.Build()`). The screen shows it
  under the title, the log starts with it, each start writes a `build` marker to the car's database, and the app's versionName is
  `0.1+core.<hash>`. `+dirty` means the tree had uncommitted changes, so it is a development build.
- **A check from the host.** `check-installed.sh` (run on the host, with the phone on USB) reads the installed versionName with adb and
  compares its hash with the tree's: CURRENT, or BEHIND with the two commands to fix it. `adapter-free.sh` runs it too, as a warning.
Not done: a prompt on the phone itself (no server or store to ask), and a git hook (too noisy while several sessions edit the tree).


### Start when in the car (2026-12-03)

The "Start when the OBD adapter is in range" box (logger screen) uses Android's companion-device feature (`AutoStart.kt`): tick it once, pick the adapter in the system dialog, and the system wakes the logger whenever that adapter comes into Bluetooth range, even with the app closed. It then starts the recorder for the car chosen on the main screen, and stops it when the adapter goes out of range (only a run it started itself). Caveats to check on the car: the adapter must be advertising when the car is off or asleep for this to wake anything (if it only powers on with the ignition, that is what triggers it); a car parked near the house may keep it "in range"; the car choice is the one last picked on the screen, so changing cars means changing it there first.

### Cars by VIN (2026-12-03)

Vehicle choice "Auto: identify the car by its VIN" (first in the list): the service connects, reads the VIN (09 02), looks it up in `garage.json` (app files folder; `mobile/garage.go`) and records into that car's own folder. A VIN's first digits pick the profile (`JTDZN3EU` Prius v, with `prius-v-2012` for model year 2012; `JM1NC` Miata; `KL4` Encore, a guess); an unknown VIN still gets its own folder `db-<last 6 of VIN>` and runs on the default profile. The first time a model is seen, it adopts the old per-profile folder (`db-mazda-nc`, ...) if that exists and nobody claimed it, so existing recordings stay with that car; a second car of the same model gets a new folder. If the car does not answer the VIN request, the run goes to `db-unidentified` (never into a known car's database). The VIN is also in the log. The "Cars (garage)" button opens a list (newest seen first): nickname (Rename), profile, VIN, model year, first and last seen, folder size, and a mark on the car being recorded. Each recording start writes a `vin: <VIN>` marker to that car's database. Not done: the triplog phone's car chips still use fixed profile ids; no way to merge or delete a car.

2026-12-04, auto-start dot: a colored dot beside the title and another beside "Start when the OBD adapter is in range", with a line that
says what it means, from the facts (not from the box): grey off; blue armed, waiting for the adapter (or armed while this run was started
by hand, so it will not stop by itself); green the adapter came into range and the recorder started by itself; red Android dropped the
adapter link (tick the box to choose it again). With the "Auto" car choice the line also says the car is identified by its VIN, and shows
the VIN once read. The box now follows the real state, and ticking it re-runs the setup when the link is missing.

2026-12-04, when it looks again: while searching the screen says when the next try is due (a countdown and the clock time), how many
tries failed and why, the wait after it and the one that follows if the next try fails too (30 s, 1 min, 5 min, 15 min, 1 h, then 2 h:
the recorder's own ladder, `Status.NextSearch` and friends, `next_look_ms` in `StatusJSON`). While connected and waiting for the car it
says so instead: it listens all the time, with no timer, and checks the engine at most every 5 s once the bus is busy. **Look now** tries
at once and starts the short waits again, and is enabled only while searching: the recorder's own wake treats a live link as lost (it was
made for a laptop waking from suspend), so pressed mid-drive it would have ended the recording. `mobile.Engine.Wake` now ignores a
wake while watching, recording or paused (test: `TestLookNowOnlyWhileSearching`).

2026-12-04, silent-bus back-off and a fuller status bar. **Back-off:** a car parked at home for hours was listened to back to back all day (the
adapter's monitor mode on, the phone woken every 1.5 s). After 10 min without bus traffic the recorder now listens every 5 s, after 30 min
every 10 s, and any traffic puts it back to continuous (`Config.QuietAfter`, `QuietGap`, `QuietLongAfter`, `QuietLongGap`; on for the phone,
off for the laptop recorder). The most a drive's start can be missed is the gap in force, 10 s at most. Test: `TestSilentBusBacksOffAndTrafficRestoresIt`.
A home Wi-Fi mode was considered and dropped: the Wi-Fi reaches the car. **Bar:** the big bar now has a headline and, under it, the timer and the
clock time of the next look or listen, and its colour says the kind of waiting: amber starting or trying right now ("LOOKING FOR THE ADAPTER…"),
orange "ADAPTER NOT FOUND, next look in 0:28 at 14:05:30", blue "CONNECTED: LISTENING FOR THE CAR" (with how long the bus has been silent),
indigo "CONNECTED: CAR QUIET, next listen in 0:07" (the back-off is on), green "RECORDING for m:ss". The small line under it explains the waits.

2026-12-04, auto-start has no timer: while "AUTO ARMED: waiting for the OBD adapter to come into range", nothing in the app counts down. Android's
companion-device feature watches for the adapter and wakes the app when it appears or leaves; how often it scans is the system's choice and
cannot be read or set. The line now says so, and shows the last event Android reported ("the adapter appeared at 14:05 (12 min ago)") or
"No event yet since it was armed at ...". The countdown (the back-off ladder) belongs to the other case: the recorder searching after a start by
hand, or after the adapter was lost.

2026-12-04, menu and warnings: the rarely used things moved into a menu at the top right (☰): **Simulate car** (a tick, clear whenever the
recorder stops), **Check car** and **Background use**. A red banner appears when background use is not allowed (tap it to allow), and also
when "Simulate car" is on and nothing runs yet ("the next Start uses the simulated car"). **Type odometer** shows only when needed: while
recording a car whose plan does not read the odometer (`odometer_planned` is false in `StatusJSON`: a gas car), or a car that should give it
and has not after 90 s; it goes away once typed in that run. `sampling.Plan.Has` says whether a plan reads a channel.

2026-12-04, odometer line: the screen shows the newest odometer known for the car and how far to trust it, from `mobile.OdometerInfo(dir)` (read
only, from the car's database; refreshed every 10 s off the screen thread; shows the last car recorded when nothing runs): **read from the car**
(and when), **typed by you** (and when, the marker `odometer typed: N mi`), or **ESTIMATED**: the newest of the two plus the distance driven since,
from the speed readings (`summary.MilesFromReadings`), shown as "≈ N mi" with the base and the miles added. Under half a mile driven since, the
whole-mile reading is shown as it is. The estimate counts only what was recorded, so it runs low if the car was driven with the recorder off.


2026-12-04, look at once (`LookSoon.kt`): while the recorder is *searching* (back-off up to 2 h) it now looks at once, and starts the waits again
from the shortest, when something says you are probably at the car: the adapter appears (the presence event used to only log when the recorder
was already running), the phone connects to a **classic** Bluetooth device (the car's hands-free; the adapter and other low-energy gadgets do not
count), starts **charging**, **loses a Wi-Fi network** (any SSID, so no location permission), or the app is **opened**; "Look now" does the same.
Automatic prompts are limited to one a minute (the button and the adapter appearing are not). Watching and recording are never touched. The
triggers are registered by `RecorderService` while it runs (new permission: ACCESS_NETWORK_STATE); the screen shows the last cause and its time.
Wi-Fi loss fires when you leave, not when you sit down, since the home Wi-Fi reaches the car. Not run on a phone yet.

2026-12-04, Auto never guesses: when "Auto" cannot read the VIN (the Miata does not answer), the recorder does **not** start. It stops at once, a red
banner says "COULD NOT READ THE CAR'S VIN … Choose the car in the Vehicle list, then press Start", and auto start is held off so the adapter
appearing again does not retry in a loop. (The Vehicle list is locked while recording, so a run that carried on as a guessed car left no way to
choose; that fallback, which had recorded the Miata as the Prius, is gone.) Pressing Start clears the banner.

2026-12-04, Databases (☰ menu): `DatabasesActivity` lists every `db` / `db-…` folder in the app's private files: the car it belongs to (garage by VIN,
or the profile the folder name says; `db-sim` is the simulated car, `db-unidentified` an old run Auto could not identify), size, months held and
when last written, with a confirmed, permanent Delete per folder. The folder being recorded now cannot be deleted. Not run on a phone yet.

2026-12-05, one start at a time: while Auto read the VIN there was no engine yet, so every "adapter in range" event started a second start thread. One
failed (banner, service stopped), another read the VIN once the car was on and published an engine for a service that no longer existed: the screen
said Recording, Stop had no service to stop and the car list stayed locked. Now `AppState.startGen/startingGen/publish/stopEngine` allow one start in
flight, a start that finishes after a stop stops its own engine instead of publishing it, and Stop stops the engine directly even without a service.
The "STARTING…" state also ends when Auto asks for a car. Not run on a phone yet.

2026-12-05, two build lines on the main screen: "app: built <time>" (Kotlin and resources, changes on every build; `BuildConfig.APP_BUILT`) and "core: …
built <time>" (the Go core, changes only when the Go code does, so a Kotlin-only build leaves it alone, by design).

2026-12-05, readable start-up: each stage of the big bar (its headline) now stays on screen at least 3 s (`STAGE_HOLD_MS`) before the next replaces it, and the
explanation under it changes with it; the timer and clock inside a stage still update every second. RECORDING and NOT RECORDING are never held.

2026-12-05, `./install-pixel-debug.sh` (in this folder, run on the HOST with the phone on USB): installs the debug APK that was built in the dev container
(`./gradlew -q :logger:assembleDebug`; the build is done in the container, JDK 17, not on the host). It shows the APK (age, app build time) and what is on the phone, asks
first if the recorder is running (installing ends it without a clean stop), runs `adb install -r` (data is kept), then `check-installed.sh`. `--dry-run` changes
nothing; `--yes` does not ask. Tested here with a fake `adb`; not run against the phone.

2026-12-05, check on a host without Go: the Gradle build writes `logger/build/core-hash.txt` (the hash the core was made from); `check-installed.sh` uses it when it cannot run
`core-stamp.sh` (no Go on the host) and then says only that the phone has the last build, not that it matches the source (the container's build already rebuilds the core when the source changed).

2026-12-06: a car whose VIN matches no profile (a 2014 Hyundai Elantra was the first) was recorded on the default profile, the Prius, and the car bar
said "2013 Toyota Prius" while its folder was `db-<last 6 of VIN>`. It now records on the new `generic-obd2` profile (standard SAE J1979
channels only, the adapter finds the protocol itself: `ATSP0`; no hybrid blocks, no odometer), and the car bar shows the garage's name
for the car ("Unknown car (VIN ...)", or its nickname) with the model year from the VIN. The garage file keeps no profile for it, so a
profile added later takes over. A start with no vehicle saved (before the screen was ever opened) is Auto, never the default car.
Data already recorded for the Elantra under the Prius plan holds Toyota channels with nothing in them: delete its folder in Databases. Not
done: the VIN read still starts the adapter as `ATSP6` (11-bit CAN), so a car on another protocol will not give its VIN; naming the make
and model needs a lookup (NHTSA vPIC) that would send the VIN out, not done without the owner's approval. Rename the car in Cars.

2026-12-07: "Look up model" on each car in Cars (☰): the make, model, year and engine from NHTSA's free vPIC decoder, kept in `garage.json` (`decoded`). Only the
model part of the VIN is sent: positions 1-8 and 10, with the check digit, plant and serial (9, 11-17) replaced by `*`, so the request is the same for every car
of that model and year (`vindecode.Pattern`; a test checks that the serial is not in the URL). The person sees the exact text and confirms before anything is
sent. The request is made by the app (Android's own networking, so DNS works), the reply is parsed in Go (`vindecode.Parse`, `mobile.SaveDecoded`). A car no
profile matched is then named by its model ("2014 Hyundai Elantra" in place of "Unknown car (VIN ...)"); a car with a profile keeps the profile's name. The lookup
never chooses a profile (naming a car is not choosing how to record it). The app gained the INTERNET permission for this, and only this: the recorder does not
use the network. `vindecode.Lookup` does the same over an `http.Client` for the laptop tools. Not run on a phone; the live decoder has not been called (a test
server stands in). The cards in Cars were light grey with the theme's light text; the text is dark now.

2026-12-11, vehicles are re-matched: the OBD_dialect table improves (the Elantra was met before its dialect existed and stayed "Unknown car", reading
on the generic dialect). `mobile.Rematch(dir)` asks `dialect.ForVIN` again for every vehicle in the garage from its stored VIN and model year, and a vehicle
moves to the dialect that now fits (its name becomes the dialect's; its nickname, folder and data do not change). It never moves a vehicle to "none"
and needs no connection: it runs when Cars is opened and before each start, and a vehicle met again is re-matched on the spot. Also: a
vehicle's old folder is `db` or `db-<dialect>` (the 2013 Prius v's is `db-prius-v`), both are looked for when its VIN is first read. Not run on a phone.

2026-12-11, known vehicles first: (1) an adapter that comes into range always starts **Auto** (reads the VIN). It used to start whatever the Vehicle list last
said, so a different vehicle than the one chosen was recorded under it. (2) **Check car** with Auto selected works: it reads as the generic dialect (before, `auto`
was rejected as an unknown profile); the odometer part of the check needs a chosen dialect. (3) Every session's note, and a `dialect` marker at each start,
says which OBD_dialect and which **state** of it recorded it: `dialect hyundai-elantra 9c1e4a07` (`dialect.Fingerprint`: eight hex digits of the start-up, thresholds and channel plan, so it moves
when the plan does, with no version number kept by hand). Data recorded before this build has no such note; the Elantra's earlier rows read on the generic plan. Vehicles added by
hand (no VIN) exist in the Go core (`mobile.AddManual`, tests) and are **not in the app yet**, by decision. Not run on a phone.

2026-12-11, vehicles added by hand are in the app. The **Vehicle** list on the main screen is now: Auto (reads the VIN), each vehicle added by hand, and "＋ Add a vehicle by hand…"
(a name, the OBD_dialect that fits, an optional model year; it gets its own folder `db-manual-<n>`). The list no longer offers a dialect as if it were a vehicle. A vehicle added
by hand is **started and stopped by the person only**: the screen says so in an amber line under the list, the vehicle bar says "MANUAL: you press Start and Stop yourself" (and "you stop it yourself"
while recording), the Vehicles screen marks its card, and the auto-start line says Auto start cannot start it. Auto start still reads the VIN, so for a vehicle whose VIN does not read (the
Miata) it will fail each time the adapter appears and ask you to choose the vehicle; leave auto start off for such a vehicle, or accept the notice. A saved choice from before (a dialect id)
is not in the list and falls back to Auto. Lights, Check car and the odometer follow the chosen vehicle's dialect. Not run on a phone.

2026-12-11, missed starts. The user reported that after a delivery stop the Miata sometimes was not recording on return. The phone's data (19 VIN reads in `db-221379`, none failed on record) says the VIN does read; a start that never
happens leaves nothing in the database, so the cause is not proven. The likely one was the 5-minute hold-off (commit `7287014`, "Stop that sticks": after you press Stop the adapter is still in range and
must not restart the recorder; the 5 minutes was a guess, not a measurement) which a failed VIN read also set, so a stop of under 5 minutes after one failed read started nothing. Changed: (1) the VIN
read is tried 5 times over about a minute (waits of 0, 5, 10, 15, 20 s) and the link is closed after the last failure; (2) a failed VIN read no longer sets the hold-off (only your Stop does), so the adapter
appearing again tries again; (3) `files/autostart.log` (new, `AutoLog.kt`, UTC) records every adapter appearance and disappearance, each VIN try, each hold-off and why, and Start/Stop by hand; read it with
`adb shell run-as obdx.logger cat files/autostart.log`; (4) the Vehicle list now holds every vehicle in the garage (one with a VIN too), not only those added by hand: choose the Miata there when its VIN will
not read and it starts into its own folder with no VIN read (marker `vehicle chosen by hand: …`, not `vin:`); the add dialog lists what is already there. Auto is still the only choice that starts by itself.
Not run on a phone.

2026-12-11, a second way to miss a start, found on the phone: `autostart.xml` held a hold-off set at 02:42:13Z by the old build while the adapter's last event was "disappeared" at 01:30Z. The hold is released only by a
"disappeared" event *after* it, so with the adapter already gone the next appearance (the car started again) was ignored. Now Stop sets the hold only when the adapter is in range (the last Android event was not
"disappeared"); a hold set otherwise, or by an older build, is dropped when the adapter next appears. Times: every time on screen and in `autostart.log` is given in the phone's zone and in Z (`Clock.kt`), for example
`21:42:13 (02:42:13Z)`; the log line is `2026-12-10 21:42:13 EST = 2026-12-11 02:42:13Z`. Not run on a phone.

2026-12-11, first phone run of the retries (Elantra, `autostart.log`): VIN tries 1 to 3 failed and try 4 read it 34 s after the adapter appeared, so the car does not answer for its first seconds and the old
single try (plus hold-off) would have missed it. The tries are now one at once, four more 5 s apart, then gaps of 10, 20, 40 and 60 s: 150 s in all (`RecorderService.VIN_WAITS`). A second "adapter appeared"
event while a start is under way is logged once as "nothing to do" instead of as a second start. Not run on a phone.

2026-12-11, the Stop hold-off is 60 s (was 5 min, a guess; flaps seen in `autostart.log` were 1 to 10 s apart): after you press Stop with the adapter in range, its next appearance is ignored unless it was away at
least 60 s (`AutoStart.HOLD_MS`). The VIN tries are one at once, five more 5 s apart, then 10, 20, 40 and 60 s: 160 s in all. Not run on a phone.

2026-12-11, Phase 2 of `PLAN.md` (one start path), built, not run on a phone. (1) `ActiveVehicle` is published with the engine in one step, so a simulated run no longer shows as real for a tick;
`AppState.vin`, `carName`, `manual`, `vehicleId`, `vehicle`, `folder` and `simulated` are now read-only views of it. (2) "Started by the adapter" is a preference (`auto_started`), not memory, and
it is cleared by every stop and by a start by hand: before, an auto start, then Stop, then a Start by hand left it set, and the adapter leaving stopped the hand-started run (the log of 2026-12-10
showed "disappeared (started by auto start: true)" after a Stop). (3) A Start waits up to 15 s for the previous engine to finish closing, and Check closes its link. Checklist for the start race
(no Kotlin test yet): with auto start on, (a) press Start, then Stop, then Start again at once: the log says "waiting for the last recording to finish closing" or starts clean, never two recorders; (b) auto start, Stop,
Start by hand, then take the phone away: the hand-started run keeps going (`autostart.log` says "started by auto start: false"); (c) Check car, then Start at once: the Start connects.

2026-12-11, Phase 3 of `PLAN.md`, first part (the screen), built, not run on a phone, never seen (no screenshots here). **Main screen:** the title and the Start/Stop/Look now/Mark row are fixed and everything between them scrolls; the build lines, the state/readings text and the log moved to a new **Diagnostics** screen (menu); the longer explanations under the state bar and the auto-start line are collapsed to one line each and open on a tap. **Readings** now come from Go as a label and a value with its unit (`mobile/readings.go`: "Engine coolant: 194 F (90 C)", "Vehicle speed: 100 km/h (62 mph)"), and Diagnostics adds how old each is; the log is newest first. **Timers:** the silent-bus back-off numbers (10 min, 5 s, 30 min, 10 s) are in the status JSON (`quiet`), set in one place (`Start`), and the explanations read them. **Accessibility:** sizes in dp, 48 dp targets (menu, buttons, box, list), the list has a description, the colour-only dots are hidden from TalkBack (the lines say the same), TalkBack announces each new stage once (not the countdown). Not done: the same dp and target pass on Vehicles, Databases and Lights; a TalkBack run; the single Vehicle row.

2026-12-11, Phase 3, the dp pass on Vehicles, Databases and Lights (`GarageActivity`, `DatabasesActivity`, `LightsActivity`), built, not run on a phone: paddings and margins in dp, every button at least 48 dp high, the Back buttons described "Back". Same as the main screen; not seen, and no TalkBack run yet.

2026-12-11, Phase 3, the single Vehicle row, built, not run on a phone. The Vehicle list (a spinner under a "Vehicle" label) is gone: the **vehicle bar** at the top is the one place the vehicle is shown and changed. Tap it while nothing records (it says "tap to change the vehicle") to choose Auto, a vehicle of the garage, or "Add a vehicle by hand"; it is locked during a run. The amber "chosen by hand" note now sits right under the bar. A saved choice that is no longer in the list falls back to Auto. Also: the odometer line reads "48 min ago, Dec 10 22:12 (Dec 11 03:12Z)" (it had two parentheses in a row). Checked on the phone through the accessibility tree (the build before this one): the title, bar, state bar, odometer, vehicle list, auto-start box and the fixed Start/Look now/Mark row all fit on a 1080x2404 screen at 390 dpi; every control is 48 dp or more.

2026-12-11, dialect fields (Phase 1 leftovers), tested, not run on a phone. `Dialect` gained **`Verified`** (a level: verified, partly verified or not verified, plus what was checked and what was not, with dates; a test fails if a dialect claims more than it names), **`Odometer`** (the source, `can-611`, or blank; a test checks it agrees with the plan, and the car check now reads it instead of `Powertrain == Hybrid`) and **`Extends`** (replaces `Family`, which no code read; a derived dialect such as the 2012 Prius v inherits the plan but not the verification). **`Default` is gone**: `dialect.Get("")` is an error, the simulated car says it is a Prius itself, the laptop tools keep a default in `main`, and the phone no longer takes the first dialect of the list as a fallback (`Dialects()` is in id order). **`Version` was not added**: the fingerprint already moves with the plan. The vehicle bar shows "· partly verified" while a vehicle records, and Diagnostics shows the dialect label and the full text (`mobile.DialectVerified`, `DialectLabel`). Not shown for a vehicle that is only chosen, not recording.

2026-12-11: install-pixel-debug.sh says which state the recorder is in. It used to call any live RecorderService "RUNNING",
which also fired while the service only waited up to 2.7 minutes for the car's VIN with nothing recorded (the app said
"Not recording"). It now reads the service's notification text: "RECORDING" or "on, <state>" ask first; "starting" or an
error text (no engine, no run) says it is safe and does not ask; an unreadable state is treated as recording. Smoke-run
with --dry-run against the phone while it waited for a VIN. Not run: a real install over a recording, or over "on, watching".

2026-12-11: pull-phone-log.sh copies the app's autostart.log from the phone to tools/obdx/archive/phone/autostart.log (gitignored host data), so it can be read without pasting. Works through the host's adb from the container too (ADB_SERVER_SOCKET).
First log read from a real run: the Elantra's VIN read on try 4 (34 s) the evening before, and on try 1 (2 s) at 11:02 on 2026-12-11; a run with the adapter not really answering took ten tries over 5 minutes and gave up cleanly. A second run shows try 9 at 10:46:50 and then nothing until 11:02:49: most likely the install killed the waiting service (not confirmed).

2026-12-11: (1) A saved "started by auto start" flag that outlived its run (the process was killed, e.g. by an install, so no stop cleared it) is dropped when the adapter disappears and no recorder is alive in the process; the log says so. (2) Each VIN read logs "try n of 10 started" before it begins, so a hung or killed try shows in autostart.log. Built; not run on the phone.

2026-12-11: `Resolve` (mobile/resolve.go) is the one call that says which vehicle a recording is for: key "auto" reads the VIN through the transport and finds or adds the vehicle; any other key is a garage id. It returns the vehicle, its dialect (generic when none matched, by either route), folder, `display` name and `by_hand`. `Identify` became internal (`identify`); RecorderService's two branches call `Resolve` and no longer build the name or the dialect fallback themselves. Rematch and folder migration stay separate (they run once per start, not once per VIN try). Go tests added (resolve_test.go); built; not run on the phone.

2026-12-11: "Wrong vehicle? Stop and choose". During a run (or a start) the vehicle bar was dead; tapping it now asks once, "Stop recording and choose another vehicle?", and says that what was recorded stays in that vehicle's database (nothing is moved or deleted). Yes stops as the Stop button does (so the 60 s hold-off applies) and opens the chooser. The bar's hint reads "wrong vehicle? tap to stop and choose". Built; not run on the phone.

2026-12-11: the vehicle bar shows how verified a vehicle's OBD_dialect is ("· partly verified") for a vehicle chosen from the list before it starts, not only while recording (Auto shows nothing until its VIN is read). PHONE-CHECKS.md lists what is built but not yet seen on a phone with a vehicle, for the user to confirm. Built; not run.

2026-12-11: Kotlin unit tests (JVM, `./gradlew :logger:testDebugUnitTest`, JUnit 4, 28 tests). The decisions that were spread through AppState and AdapterPresenceService moved, with the same behaviour, into plain Kotlin (`StartRules.kt`): `StartGate` (one start at a time; a Stop makes the start under way stale; Start, Stop, Start at once gives one live start) and `AdapterRules` (appearing: start, already running, start under way, held after a Stop and for how long, an old hold dropped; disappearing: leave a hand-started run, stop an adapter-started one, drop a stale flag; no hold when the adapter is already away). Also `Clock` (local and Z, day given twice). Not covered, because they need Android or a car: the service, the screens, Bluetooth, the Check-then-Start case. The refactor touched the auto-start path that was proven on 2026-12-11: built, tests pass, not yet run on the phone (PHONE-CHECKS.md item 15).

2026-12-11: OdometerProvider is no longer open to every app on the phone. It needs the permission `obdx.logger.permission.ODOMETER` (protection `signature|knownSigner`): granted to apps signed with this app's key and to the one key named by its SHA-256 digest in the manifest, which is the triplog phone app's debug key (`triplog/phone/android/debug.keystore`; checked: the built triplog APK's signer digest equals the manifest's). No shared key was needed, so neither app has to be uninstalled (which would delete its data). `adb shell content query` is now refused too. The triplog phone app declares the permission (`uses-permission`). Built both APKs and read the manifests (protection level 0x08000002); not run on the phone: if triplog's odometer stops filling in after the install, this is the first suspect (PHONE-CHECKS.md item 16).

2026-12-11: a footer on the main screen again: "app built Dec 11 13:05 (Dec 11 18:05Z) · core src 913c92a2, commit 085cb70+dirty" (small text under the Start/Stop row; the longer lines stay on Diagnostics). `Clock.iso` formats the build time in both zones (tests added; 30 unit tests). triplog/phone/install.sh now installs the obdx logger before triplog (the logger defines the odometer permission triplog needs). Built; not seen on the phone.

2026-12-11: the recorder state "watching" is renamed "listening" everywhere it is the state (Go: `recorder.Listening`, the status JSON `"state":"listening"`, `ListenGap`, the laptop screens' state word, the phone's state bar code, notification text "on, listening (not recording)"; DATA-STORE.md, READMEs). Earlier entries in this file keep the old word. The state was never written to a database, so no recording needs changing; `install-pixel-debug.sh` does not depend on the word. Go tests, `go vet` and Kotlin tests pass; not seen on the phone (PHONE-CHECKS.md item 18).

2026-12-11: one settings file and one adapter address. `AppSettings` (file "settings") replaces four preference files ("obdx": the scanned adapter; "autostart": the adapter chosen for auto start, its events, the hold-off, "started by the adapter"; "MainActivity": simulate, the chosen vehicle, the last folder; "lastcar": the last run's folder and dialect, which also held a second "vehicle" key with another meaning, now `last_dialect`). On the first open it copies the old files in (`AppSettingsMigration.plan`, 9 unit tests, 39 in all) and logs "settings: moved the saved choices from four preference files into one"; the old files stay, unused. The adapter address is one value: choosing the adapter for auto start sets it; a scan sets it only when auto start is off; turning auto start off keeps it (the recorder still connects to it directly). With auto start on, the scan accepts only that adapter, so a neighbour's OBD adapter is never taken for it (a message says "the chosen adapter … is not in range" if it is not found). "Auto start is on" is now its own saved flag instead of "an address exists". Built; tests pass; not run on the phone (PHONE-CHECKS.md items 19, 20).

2026-12-11: review of the settings move on the phone (read over adb) found a bug in the build just installed: the picker gives the adapter address in lower case ("66:1e:87:05:04:78") and the scan in upper case, so the strict scan filter would never match the chosen adapter and `getRemoteDevice` rejects lower case (the direct reconnect would fail too). Fixed: the address is kept and read back in upper case (also a lower-case value an earlier build saved), every comparison ignores case, the picker's lower case is used for the calls that were made with it, and the migration no longer reports a case-only difference (unit test added). New menu item "Auto start log": autostart.log on the phone, newest first (`AutoLogActivity`, `AutoLog.read`, 3 tests). 43 unit tests pass. Built; not run.

2026-12-11: the main menu (☰) is organised: three groups with a line between them, each alphabetical by its first words, each title "Name: what it is for". Vehicle: Check car, Lights, Vehicles. Recorder: Background use, Release the adapter, Simulate car. Records: Auto start log, Databases, Diagnostics. The list and its order are data (`MainMenu.kt`) with 4 tests that keep each group alphabetical, so a new entry cannot land out of place. Review of the previous install on the phone: current (13:54 local), settings intact, no new log events (no adapter in range). 47 unit tests pass. Built; not seen on the phone.

2026-12-11: Auto start log and Diagnostics had no Back button (only the system back gesture, unlike Vehicles, Databases and Lights); both now have "← Back" at the top, 48 dp, described "Back". Built; not seen.

2026-12-11: vehicle facts moved out of the dialects. (1) A dialect's name has no year or trim ("Toyota Prius v", "Mazda MX-5 Miata (NC)", "Hyundai Elantra (MD)", "Buick Encore (1.4 L turbo)"); a vehicle's default name is its VIN's model year plus that name ("2013 Toyota Prius v"; `vehicleName` in mobile/garage.go, also for a vehicle added by hand with a year). Vehicles already in the garage keep the name they were stored with. (2) `prius-v-2012` and `prius-v-used` are removed, with `derive`, `Extends` and `Dialect.Year` (nothing read them): a 2012 Prius v matches `prius-v`, and a car being looked at is a vehicle with its own folder; the laptop used-car check is `obdx -check -vehicle prius-v` (the check writes no database). (3) `Verification.Years` says which model years a check was made on (Prius v: 2013; Miata: 2012; Elantra: 2014) and `Verification.For(year)` gives another year (or none) "not verified" with the reason; `DialectVerified(id, year)` takes the year and the phone passes the vehicle's (`ActiveVehicle.year`). So a 2012 Prius v will show "not verified" until it is checked, where it would have shown "verified" by sharing the 2013's claim. New dialect tests keep years and "bought/used" out of names and notes. Go tests pass; built; not run on the phone (PHONE-CHECKS.md item 21).

2026-12-11: backup allowed for both apps (`allowBackup` was off). The logger has `data_extraction_rules.xml`: cloud backup carries only garage.json, checks/ and autostart.log (Google's cloud backup stops completely above 25 MB per app, and the recordings are about 40 MB: Miata 17 MB, its legacy copy 17 MB, the rest 7 MB), device-to-device transfer carries everything except `db-sim`, and neither carries the preference files (the companion-device association, the hold-off and "started by the adapter" are tied to this phone). Triplog: `allowBackup` on, everything. New `backup-phone.sh` copies the logger's `files/` and `shared_prefs/` and triplog's database to `tools/obdx/archive/phone-backup/` as dated tars; first run 2026-12-11 19:34: logger 41 MB (including `db-prius-v` 2.0 MB, `db-prius-v-2012` 1.2 MB, both real data per the user, and the two Miata copies), triplog 0.4 MB with its WAL; SQLite integrity check ok on the three databases I opened. Found while writing it: `tar tf | grep -q` under `set -o pipefail` fails when grep exits early. Built; not installed (PHONE-CHECKS.md item 22).

2026-12-12: build tools moved to Android Gradle Plugin 9.5.3, Kotlin 2.5.0 and Gradle 9.9.3 (Dependabot PR 10, tried on a branch before merging). AGP 9 has Kotlin built in, so the `org.jetbrains.kotlin.android` plugin line is removed from `logger/build.gradle.kts` and from triplog's `app/build.gradle.kts`; the `kotlin { compilerOptions }` blocks needed no change. `val buildCore by tasks.registering(Exec::class)` became `tasks.register<Exec>("buildCore")` (the delegate form is deprecated for Gradle 10). Results: the logger's 47 unit tests and triplog's 27 pass, both debug APKs build, and their permissions are as before. Left as is: gradle.properties `android.useAndroidX=false` is deprecated by AGP 9 (a warning only; neither app uses AndroidX). Not run on the phone: see PHONE-CHECKS 24.

2026-12-14: ticking "Start when the OBD adapter is in range" now lets go of everything the app holds on the adapter first (`MainActivity.releaseHolds`): a run in progress or starting is stopped (which closes its Bluetooth link), and the hold-off a Stop left is cleared. It sets no new hold-off. Why: the user's search in Android's picker listed no adapter (Buick, 2026-12-13 about 17:25); an adapter with a connection does not advertise, so a picker started while this app was connected cannot list it [likely, not proven: `autostart.log` has no entry between 17:23:21 and 17:26:12, so the app made no attempt then, and the cause of the empty list is not shown by it]. Built (debug APK compiled), not run on the phone.


2026-12-17: "Look now" showed no change on screen: the status the screen reads is published once per recorder loop pass, and a try
(an 8 s scan on the phone) runs inside the pass, so the old "next look in …" countdown stayed up until the try ended. The recorder now
publishes "a try is under way" (searching, no next-try time) before it starts one, so the bar says "LOOKING FOR THE ADAPTER…". Test:
`TestStatusSaysATryIsUnderWayWhileItRuns`. Not yet seen on the phone.

2026-12-20: the odometer provider's `status` call also returns `car_name`, the garage's name for the car being recorded (the nickname when there is one), so triplog can write the car on a shift when it has no chip for it (its "Other" chip). Not yet seen on the phone.
