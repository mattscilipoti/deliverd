# obdx on Android

The phone recorder: the obdx recorder (Go) running in a foreground service on a Pixel, with Android supplying Bluetooth, the service and the
screen. It records every vehicle you own into its own database. Where it is going: `PLAN.md`. What was built when: `CHANGELOG.md`. Open ideas:
`TODO.md`. The data design is in `../DATA-STORE.md`; what each vehicle's OBD answers are in `../OBD-NOTES.md`.

## Words
- **OBD_dialect** ("dialect"): the rules for a group of vehicles that read and translate OBD the same way (adapter start-up, voltage thresholds, channel plan). Go package `dialect`.
- **vehicle**: one physical vehicle, by VIN (or added by hand when it has none). Has one dialect and one database folder.
- **stint**: from Start (or the adapter appearing) to Stop. One vehicle, one dialect.
- **session**: one engine-awake stretch inside a stint, usually one drive.

## Layout
- `../mobile/` (Go): the engine: `Start`, `Stop`, `Wake`, `Mark`, `StatusJSON`, the garage (`garage.go`), folder migration, `Resolve` (which vehicle, its dialect and folder: read from the car, or chosen), `Check`. Built into an .aar with gomobile. Kotlin implements `Transport`, `Link` and `Logger`.
- `../dialect/` (Go): the dialects and `ForVIN`, which picks one from a VIN.
- `../sim/` (Go): a simulated Prius behind an ELM327 adapter. "Simulate car" (menu) runs the real recorder against it: no Bluetooth, no car, its own folder `db-sim`.
- `logger/` (Kotlin): `BleLink`/`BleTransport` (Bluetooth), `RecorderService` (foreground service, `AppState`, `ActiveVehicle`), `MainActivity` (the screen), `DiagnosticsActivity`, `AutoStart` (starts when the adapter appears), `AutoLog`, `LookSoon` (look at once), `Clock`, `AutoLogActivity` (menu: Auto start log, the file autostart.log newest first), `GarageActivity`, `DatabasesActivity`, `LightsActivity`, `OdometerProvider` (the odometer estimate for the triplog phone app; reading it needs the permission `obdx.logger.permission.ODOMETER`, granted only to this app and to the app signed with triplog's debug key, whose SHA-256 digest is in the manifest: install the logger first, then triplog; another signing key means changing that digest).

## Build and install
The build runs in the devcontainer (JDK 17, Android SDK, gomobile: `.devcontainer/install-android.sh`). The install runs on the host, with the phone on USB.

```
cd tools/obdx/android && ./gradlew -q :logger:assembleDebug     # container: builds the Go core first if its sources changed
./gradlew -q :logger:testDebugUnitTest                           # container: the Kotlin unit tests (start gate, adapter rules, clock)
./install-pixel-debug.sh                                         # host: installs, keeps data, then runs check-installed.sh
```

- The APK is `logger/build/outputs/apk/debug/logger-debug.apk`. Check its time against `date` after a build.
- `./install-pixel-debug.sh --dry-run` changes nothing; `--yes` does not ask. It asks first if the recorder is running (installing ends it without a clean stop).
- The Go core is compiled into the APK, so a Go change does nothing on the phone until the app is rebuilt and installed. `build-core.sh` rebuilds the core alone.
- The core's stamp is `src <hash>, commit <commit>[+dirty], built <time>` (`mobile.Build()`): shown under the title, written as a `build` marker at each start, and in the versionName `0.1+core.<hash>`. `check-installed.sh` (host) compares the phone's hash with the tree's: CURRENT or BEHIND.
- **16 KB pages.** The Pixel 10 refuses a native library aligned to 4 KB. `build-core.sh` passes `-Wl,-z,max-page-size=16384`. After changing the build, `llvm-readelf -lW libgojni.so | grep LOAD` should end in `0x4000` and `zipalign -c -P 16 -v 4 logger-debug.apk` should say "Verification successful".
- **One adapter link.** The adapter takes one Bluetooth connection. Before using it from the laptop, run `tools/obdx/adapter-free.sh` on the laptop (FREE or BUSY) and close Car Scanner yourself; on the phone use menu → Release the adapter.

## Vehicles
- **Auto** (first in the Vehicle list) reads the VIN (09 02), looks it up in `garage.json`, and records into that vehicle's folder. The dialect comes from the VIN's first characters and model year (`dialect.ForVIN`: longest prefix wins; a dialect that lists the year beats one that does not). A VIN no dialect matches records on `generic-obd2` (standard channels only), never on the Prius. Auto never guesses: if the VIN cannot be read nothing is recorded and a red banner asks you to choose the vehicle.
- **The VIN is retried.** A car may not answer in its first seconds (the Elantra took 34 s). The tries are at once, then five more 5 s apart, then 10, 20, 40 and 60 s: 160 s in all (`RecorderService.VIN_WAITS`).
- **Every vehicle in the garage is also in the Vehicle list.** Choose one there and press Start to record into its folder without reading the VIN (for a vehicle whose VIN will not read). Nothing starts or stops it but you, and the screen says so ("CHOSEN BY HAND", amber line). The database gets a `vehicle chosen by hand: …` marker instead of `vin:`.
- **"＋ Add a vehicle by hand…"** is for a vehicle that has never given a VIN: a name, the dialect that fits, an optional year. Its folder is `db-manual-<n>`.
- **Re-matching.** When the dialect table improves, a vehicle already in the garage moves to the dialect that now fits (never to none), on opening Vehicles, before each start and when it is met again. Its name, folder and data do not change.
- **Vehicles (menu)** lists them: nickname (Rename), dialect, VIN, year, first and last seen, folder size. "Look up model" asks NHTSA's vPIC for the make and model; only the model part of the VIN is sent (positions 1-8 and 10; the check digit, plant and serial are `*`), you see the exact text and confirm first. The app has the INTERNET permission for this and only this.
- **Folders** are `db-<last 6 of VIN>`, `db-manual-<n>` and `db-sim`. A folder named for a dialect from before (`db`, `db-prius-v`, `db-mazda-nc`) is copied once to the vehicle's folder, never over data, never when another vehicle shares the dialect; the old one stays, marked "old copy … kept for confirmation", until you confirm or delete it in Databases.
- **Databases (menu)** lists every folder with its vehicle, size, months and last write, and deletes one after a confirmation (not the one being recorded).

## Starting and stopping
- **By hand:** Start / Stop. The recorder connects, waits for the car, records sessions while the engine is awake, and listens again.
- **Auto start** (tick the box, pick the adapter in the system dialog): Android's companion-device feature wakes the app when the adapter appears or leaves, even with the app closed. An appearance always starts **Auto**. Nothing counts down in the app while armed; how often Android scans is the system's.
  - The adapter leaving stops a run **only if the adapter started it** (kept in the settings file, cleared by every stop and by a Start by hand).
  - **Ticking the box releases the adapter** first: a run in progress or starting is stopped (its Bluetooth link closed, because an adapter with a connection does not advertise and Android's picker would not list it) and any hold-off is cleared. No new hold-off is set.
  - **Stop holds auto start off for 60 s** (`AutoStart.HOLD_MS`), and only while the adapter is in range: after Stop you are still in the car, and a flap of the adapter's link must not undo the Stop. If the adapter is already out of range there is no hold. A failed VIN read sets no hold.
  - `files/autostart.log` records every decision (adapter appeared or left, each VIN try and why it failed, hold-offs, Start and Stop by hand). A start that never happened leaves nothing in the database, so this is where to look: `adb shell run-as obdx.logger cat files/autostart.log`. It is cut to its newest half past 200 KB.
- **Look now** (and, while searching, the triggers in `LookSoon`: the adapter appears, a classic Bluetooth device such as the car's hands-free connects, charging starts, a Wi-Fi network is lost, the app is opened) tries at once and starts the waits again from the shortest. At most one automatic prompt a minute. Listening and recording are never touched.
- **Waiting rhythm.** While searching: 30 s, 1 min, 5 min, 15 min, 1 h, then 2 h (the recorder's own ladder). While connected and the bus is silent: back to back, then every 5 s after 10 min and every 10 s after 30 min; any traffic puts it back to continuous.
- **A start waits** up to 15 s for the previous engine to finish closing; only one start can be in flight.

## The screen
The title and the Start / Stop row stay put; everything between them scrolls.
- A **vehicle bar**: the vehicle's name in a colour of its own, and how the app knows it (read from the VIN, or chosen by hand). It is also the chooser: tap it while nothing records to pick Auto, a vehicle of the garage, or add one by hand. A vehicle chosen by hand gets an amber note under the bar.
- A **state bar** with one short line under it: grey NOT RECORDING; amber starting or looking; orange adapter not found (next look's countdown and clock time); blue connected, listening for the car; indigo connected, car quiet (back-off on); green RECORDING m:ss; red a failed start or the simulated car. Each stage stays on screen at least 3 s. **Tap the bar** for the longer explanation (the waits, the back-off numbers, which prompts look at once); TalkBack announces each new stage once.
- The **odometer line**: read from the car (and when), typed by you (and when), or ESTIMATED: the newest of the two plus the distance driven since, from the speed readings (shown "≈ N mi" with the base). The estimate counts only what was recorded. **Type odometer** shows when a vehicle's plan does not read it; typed values are saved as markers (`odometer typed: N mi`).
- The **auto-start box** with one line under it (tap it for more). The dots beside the title and the box are colour only (grey off, blue armed, green started by the adapter, red Android dropped the link) and are hidden from TalkBack; the lines say the same in words.
- **Start / Stop**, **Look now** (enabled only while searching) and **Mark**, at the bottom.
- **Menu (☰):** Lights (reset a warning light), Simulate car (clears whenever the recorder stops), Check car (VIN, lamp, trouble codes, readiness monitors; needs the recorder stopped; the report shows on the main screen and the JSON goes to `files/checks/carchecks.jsonl`), Allow background use, Release the adapter, Vehicles, Databases, **Diagnostics**.
- **Diagnostics** holds what is for finding out, not for using: the build (app and core), the recorder's state line and volts, the latest readings (label, value with its unit and temperatures in °F first, how old), and the log, newest first. The text of each reading comes from Go (`mobile/readings.go`), and the back-off numbers in the explanations come from the recorder's status, so the screen repeats neither.
- Every time is shown in the phone's zone and in Z, for example `21:42:13 (02:42:13Z)` (`Clock.kt`).

## Data
Each vehicle's folder under the app's private `files/` holds `obdx-YYYY-MM.db` files (same schema as the laptop's). A debug build lets you pull one:

```
adb exec-out run-as obdx.logger cat files/db-221379/obdx-2026-12.db > obdx-2026-12.db
```

- Every session's note says which dialect recorded it and which state of it: `dialect hyundai-elantra 9c1e4a07` (`dialect.Fingerprint`: eight hex digits of the start-up, thresholds and channel plan, so it moves when the plan does). Each start also writes `build`, `dialect` and `vin:` (or `vehicle chosen by hand: …`) markers.
- `garage.json` (vehicles), `checks/carchecks.jsonl` and `autostart.log` are in `files/` too.
- Keep recorded data out of the repo; it is managed separately.

## What has run on the phone, and what has not
- **Run on the phone:** the simulated car; real Bluetooth recording in the Miata and the Elantra; Auto reading both VINs; the folder migration; auto start with the VIN retries (Elantra, 2026-12-10: tries 1 to 3 failed, try 4 read it at 34 s).
- **Built; not confirmed on the phone** (no evidence either way in the data): the Phase 3 screen (scrolling main screen, Diagnostics), the 60 s Stop hold-off, the 160 s retry schedule, `ActiveVehicle` and the other Phase 2 changes, starting a chosen vehicle by hand, adding a vehicle by hand, the odometer fallbacks on the Miata, look-at-once triggers, Check car on a real car.
- **Checks for the start race.** (a) Start, Stop, Start again at once never gives two recorders, and (b) a run started by hand is not stopped by the adapter leaving, are now unit tests (`StartGateTest`, `AdapterRulesTest`). Still by hand, with a vehicle: (c) Check car, then Start at once: the Start connects (in `PHONE-CHECKS.md`).

## Saved settings
One preference file, `settings` (`AppSettings.kt`), holds every saved choice: the adapter address (one, kept in upper case, compared without regard to case: the one chosen for auto start, else the one the last scan found; with auto start on the recorder connects only to that adapter), whether auto start is on, the adapter's last event and the hold-off after a Stop, "started by the adapter", the chosen vehicle, "Simulate car", and the last real run's database folder and OBD_dialect. The first run of a build that has it copies the four older files (`obdx`, `autostart`, `MainActivity`, `lastcar`) into it and writes a "settings: moved…" line to `autostart.log`; the old files are left unused, not deleted. A change to what is saved goes in `AppSettingsMigration.K` and its test.

## Backup
Android's backup is on for both apps (`allowBackup`). Two limits to know. **Google's cloud backup stops completely above 25 MB per app**, and the logger's recordings are over that (the Miata's database alone is 17 MB), so its cloud backup carries only the small files: the garage, the car checks and the auto start log (`logger/src/main/res/xml/data_extraction_rules.xml`). Device-to-device transfer (a new phone) has no such limit and carries everything except the simulated car; neither carries the preference files, which belong to this phone. And an app installed with adb rather than from the Play Store is backed up but is not always restored when it is installed again, so do not rely on the cloud copy for the recordings.

For the recordings, `./backup-phone.sh` copies the logger's data (`files/` and `shared_prefs/`, without `db-sim`) and triplog's database from the phone to `tools/obdx/archive/phone-backup/` as dated tar files (gitignored host data; read-only on the phone; refuses to copy the logger's databases while its recorder runs unless `--force`; old tars are never deleted). The triplog tar is in the form `triplog/phone/install.sh --restore <tar>` puts back. Run it before a reinstall that changes the signing key, and now and then.
