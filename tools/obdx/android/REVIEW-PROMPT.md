# Prompt for a new session: review and update the obdx logger's functionality and UI


You are reviewing and then improving the **obdx logger**, an Android app that records a car's OBD-II data in the
background on the owner's Pixel 10. The app grew one request at a time over about a week, so its screen and its
behaviour now carry the history of those requests more than a design. Your job: read what exists, work out what is
actually needed, tell the owner what you found, then update the functionality **and** the UI together, and keep the
docs true. Do not just polish what is there; some of it should be removed, merged or moved.

## What it is

- A Go core (`tools/obdx/mobile`, built into `android/logger/libs/obdx-core.aar` with gomobile) plus Kotlin
  (`android/logger/src/main/kotlin/obdx/logger/`): `MainActivity` (the screen), `RecorderService` (foreground service
  that owns the engine), `AutoStart` (starts the recorder when the OBD adapter comes into range, through Android's
  CompanionDeviceManager), `LookSoon` (system events that make a searching recorder look at once), `BleTransport` /
  `BleLink` (Bluetooth LE to a VeePeak ELM327-style adapter), `GarageActivity` (cars by VIN), `DatabasesActivity`
  (folders, sizes, delete), `OdometerProvider`.
- The Go recorder (`tools/obdx/recorder`) has states searching, listening, recording, paused; a search back-off ladder
  (30 s, 1 m, 5 m, 15 m, 1 h, 2 h); a quieter listen schedule when the bus is silent; sessions, markers and decoded
  channels in SQLite (one file per UTC month, one folder per car).
- Cars: 2013 Toyota Prius v (`prius-v`), a 2012 Prius v bought 2026-12-03 (a `prius-v` vehicle: its own folder by VIN), a 2012
  Mazda MX-5 Miata NC (`mazda-nc`; every real phone drive so far is the Miata), a Buick Encore placeholder.
  Profiles are in `tools/obdx/profile`; layers are family, model year, individual car.
- Start with: `android/README.md` (dated running notes, the best history), `android/TODO.md`, `tools/obdx/OBD-NOTES.md`
  (sections 11.x: the Miata, odometer research, the 2012 Prius v checklist), `tools/obdx/DATA-STORE.md`,
  `android/review-drive.py` (reviews a car's database after a drive), `android/check-installed.sh`.

## What we have learned that the design must respect

1. **One car, one database.** Readings of different cars, or simulated ones, must never mix. Folders are `db`,
   `db-<profile>`, `db-sim`, plus VIN-based folders from the garage. Never guess the car: an earlier fallback recorded the
   Miata as the Prius. Now, when Auto cannot read the VIN, nothing records and the screen asks for a choice.
2. **The car list is locked while recording.** That made every wrong-car run hard to fix. Decide deliberately what may
   change during a run and what must be impossible, and say why on screen.
3. **Simulated runs were mistaken for real ones.** Anything simulated must be unmistakable, one run only, and never a
   leftover setting.
4. **Stale builds waste days.** The Go core is stamped by a hash of its source (`core-stamp.sh`); the screen shows the core
   stamp and the app build time. They are different lines on purpose (the core changes only when Go code does).
5. **Start races.** While Auto reads the VIN there is no engine yet, and the adapter flaps in and out of range, so the
   system's presence events arrive repeatedly. A second start thread once published an engine for a dead service: the
   screen said Recording, Stop did nothing and the car list stayed locked. This was fixed (`AppState.startGen`,
   `publish`, `stopEngine`); keep that behaviour under test or at least in a written checklist.
5b. The owner can see the phone's bus-silent behaviour at home (their Wi-Fi reaches the car): back-off timers get long
   overnight, so something must reset them when the owner approaches the car (`LookSoon`: adapter appeared, classic
   Bluetooth connected, charging started, Wi-Fi lost, app opened, Look now).
6. **Odometer.** A Prius gives it passively (CAN ID 611). The Miata has no known source (an MS-CAN hypothesis, unverified).
   Fallbacks exist: typed anchor, speed integrated into miles, `dist_cleared`. The screen shows the newest odometer and
   whether it was read, typed or estimated, and when.
7. **Readability.** Messages under the big bar changed faster than they could be read; stages now hold 3 s. Multi-sentence
   explanations were the main complaint. Prefer short, specific text; one thing per line.
7b. **VIN reads can fail early.** The Miata did not give its VIN on the first attempt of a cold start and did on a later one
   (the car may not be ready, or in accessory mode). Today one failure ends the attempt and asks for a choice. A short
   retry before giving up is an open idea. The Bluetooth link opened for the VIN read is not closed explicitly (the Link
   type has no close); check whether that matters.
8. **Battery and car drain.** A phone that stays connected to a parked car's adapter all night is a real cost; the silent-bus
   back-off exists for that. Do not undo it, and keep any number shown on screen in step with the setting that produces it
   (some wording still hardcodes 10 min / 5 s / 30 min / 10 s: pass them through the status instead).

## The screen today (top to bottom), as of commit bb7208c

Title and a ☰ menu (Simulate car, Check car, Background use, Cars (garage, by VIN), Databases); an orange background-use
warning; a red banner for the simulated car or for "could not read the VIN"; a coloured **car bar** (the active car's
name in a colour of its own, and how it is known: VIN, chosen, selected, simulated, none chosen); two build lines (app
build time, core stamp); the big **state bar** (headline, timer, clock time; each stage held at least 3 s,
`STAGE_HOLD_MS`) and a multi-sentence explanation under it; Start/Stop (one toggle), Look now, Mark; the odometer line
and a conditional "Type odometer" button; the Vehicle list (Auto, then each profile; locked while recording); the
auto-start checkbox, a coloured dot and a line; a status text with the latest readings; a log box.

Known weak spots, from the owner's use: the explanation under the state bar is several sentences and is the text that
could not be read; the car is named in three places (car bar, Vehicle list, status text) and the auto-start line adds a
fourth mention of the VIN; the Vehicle list and the auto-start choice are two controls for what is really one decision
(which car, and whether it starts by itself); the status text and the log box duplicate each other during a run; the main
screen carries both the controls and a lot of diagnostics.

## What to do

1. **Review, read-only first.** Read the code and the notes. Build a list of every state the user can be in (not started,
   starting, searching, connected and quiet, listening, recording, paused, failed, no car chosen, simulated, auto-started,
   stopped by hand with auto-start held off) and what the screen shows for each. Find states that look the same but are
   not, states that look different but are the same, controls that are enabled when they should not be, and text that
   is wrong, stale, hardcoded or too long. Check the Go side too: `mobile/mobile.go` status fields, `recorder` state
   changes, whether anything the screen computes should be computed in Go once.
2. **Say what you found and what you propose, short.** Where a choice is the owner's (what to hide, what to remove, what
   a first-time setup should look like), ask, with a recommendation. Otherwise decide and say so.
3. **Update both.** Functionality and UI together: for example fewer controls on the main screen with the rare ones in
   the menu, one place for each fact, one vocabulary (sessions, markers, channels, readings, car, adapter), a car
   switch that cannot silently record under the wrong car, and a clear "what is it doing right now and what happens
   next" line. Keep Go tests passing and add tests for logic you move into Go.
4. **Keep the docs true.** Update `android/README.md` (a dated note), `TODO.md`, and `OBD-NOTES.md` where facts change. Give
   every new `.go` file a purpose header at the top and keep existing headers current. Use the project's one
   vocabulary, and call out any term you rename.

## Decisions the owner has already made (do not re-open without a reason)

- Background use is the default; warn loudly when it is off. Rarely used items live in the ☰ menu.
- The owner's home Wi-Fi reaches the car, so a "home mode" based on Wi-Fi would not work; leaving a Wi-Fi network is only one
  of several triggers that make a searching recorder look at once.
- Pressing Stop holds auto-start off until the adapter has been away 5 minutes or Start is pressed.
- Auto never guesses the car; without a VIN it records nothing and asks for a choice.
- Temperatures: °F first, °C in parentheses. Every number shows its source.

## Rules of this workspace

- Start each reply with the apps affected. Say what is built, what is tested, and what is not run on a phone.
- Show every number with its source; temperatures in °F first, then °C in parentheses.
- Build in the container; the owner installs on the phone. Give the install command in the project's format: a prose line
  naming the directory, and the bare command in the code block. Build the APK with `./gradlew -q :logger:assembleDebug`
  from `tools/obdx/android`; check `logger-debug.apk`'s timestamp against `date` before saying it is built.
- Compile-check Go with `go build -o /dev/null .` (never a plain `go build`, which leaves a binary). Run `go vet ./...` and
  `go test ./mobile ./summary ./sampling ./recorder` from `tools/obdx`.
- Do not commit unless asked. When asked, stage only your own hunks: other sessions leave uncommitted work in the same
  tree (picr, health/coldstart, screen.go, `.devcontainer`, `picr-web/README.md` have been theirs). Test the staged state
  in a clean copy: `git checkout-index -a --prefix=/tmp/idx/`.
- Reach the phone from the container with `ADB_SERVER_SOCKET=tcp:host.docker.internal:5037 adb ...` when it is plugged in.
  Do not take screenshots (the phone shows private apps); `adb shell uiautomator dump` gives the app's text safely.
  Read a car's database with `adb exec-out run-as obdx.logger cat files/<folder>/obdx-YYYY-MM.db` (and `-wal`, `-shm`).
- Ask before deleting data on the phone or in the repo; look at the target first.

## Not verified on a phone yet (treat as open, do not assume it works)

The look-at-once triggers (Bluetooth connect, charging, Wi-Fi loss), the quiet-mode back-off timing, the odometer line with
a real Prius read, the stage hold, the start-race fix, the 2012 Prius v first connection (VIN model-year character,
hybrid blocks, odometer frame against the dash, ready voltage, inverter temperatures against Car Scanner), and the
Miata's MS-CAN odometer idea (owner to check OBD pins 3 and 11).

## Deliverable

A short written review (what is confusing or wrong, ranked), the agreed changes made in code and docs, tests passing,
an APK built, and a list of what the owner should check on the phone first.
