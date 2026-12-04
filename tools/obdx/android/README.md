# obdx on Android

The phone recorder for the Prius v: the obdx recorder (Go) running in a foreground service on a Pixel,
with Android supplying Bluetooth, the service and the screen. Plan and decisions: see "Status" below and
`TODO.md`. The data design is in `../DATA-STORE.md`; the phone is the one recorder that owns the adapter.

## Layout
- `../mobile/` (Go): the engine. `Start`, `Stop`, `Wake`, `Mark`, `State`, `StatusJSON`. Built into an .aar
  with gomobile. Kotlin implements `Transport`, `Link` and `Logger`.
- `logger/` (Kotlin): the logger app. `BleLink` and `BleTransport` are a port of `../elmble`;
  `RecorderService` is the foreground service; `MainActivity` is a spike screen.
- `../sim/` (Go): a simulated Prius behind an ELM327 adapter (sleep, wake-up burst, a drive with coolant warming
  up). The logger's "Simulate car" switch runs the real recorder against it: no Bluetooth, no car.
- Later: `health/` (the health app, reading through a ContentProvider the logger exposes).

## Build (in the devcontainer)
Needs the devcontainer's JDK 17, Android SDK and gomobile (`.devcontainer/install-android.sh`).

```
tools/obdx/android/build-core.sh                      # Go core -> logger/libs/obdx-core.aar (after any Go change)
cd tools/obdx/android && ./gradlew :logger:assembleDebug
```

The APK is `logger/build/outputs/apk/debug/logger-debug.apk`. Install it on the phone with `adb` (USB debugging,
or Wireless debugging paired from the container); USB does not reach the container, so use the host's `adb`
or the wifi pairing:

```
adb install -r logger-debug.apk
```

## Before connecting the phone to the real adapter
The adapter takes one Bluetooth connection at a time. On the laptop (not in the devcontainer), run
`tools/obdx/adapter-free.sh`: it checks the recorder service, recorder and tool processes, coolmon, the
`/tmp/obdx.lock` holder, the resume service and the old cron snapshot job, and says FREE or BUSY (exit 0 or 1).
It cannot see other phones: close Car Scanner yourself.

## 16 KB pages
The Pixel 10 uses 16 KB memory pages and refuses a native library aligned to 4 KB ("This app is not 16kb
compatible"). `build-core.sh` passes `-Wl,-z,max-page-size=16384` to the linker (NDK r27 does not by default).
Check after changing the build: `llvm-readelf -lW libgojni.so | grep LOAD` should end in `0x4000`, and
`zipalign -c -P 16 -v 4 logger-debug.apk` should say "Verification successful".

## Data
The logger writes `obdx-YYYY-MM.db` files (same schema as the laptop) to its private folder
`files/db`; the simulated car writes to `files/db-sim`, so simulated readings never mix with real ones. A debug build lets you read it: `adb exec-out run-as obdx.logger cat files/db/obdx-2026-11.db > obdx-2026-11.db`.
Experiment output and anything else that is not the sampling plan stays out of it (see `TODO.md`).

## Status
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

## Start when in the car (built 2026-12-03, not run on the phone yet)

The "Start when the OBD adapter is in range" box (logger screen) uses Android's companion-device feature (`AutoStart.kt`): tick it once, pick the adapter in the system dialog, and the system wakes the logger whenever that adapter comes into Bluetooth range, even with the app closed. It then starts the recorder for the car chosen on the main screen, and stops it when the adapter goes out of range (only a run it started itself). Caveats to check on the car: the adapter must be advertising when the car is off or asleep for this to wake anything (if it only powers on with the ignition, that is what triggers it); a car parked near the house may keep it "in range"; the car choice is the one last picked on the screen, so changing cars means changing it there first.

## Cars by VIN (built 2026-12-03, not run on the phone yet)

Vehicle choice "Auto: identify the car by its VIN" (first in the list): the service connects, reads the VIN (09 02), looks it up in `garage.json` (app files folder; `mobile/garage.go`) and records into that car's own folder. A VIN's first digits pick the profile (`JTDZN3EU` Prius v, with `prius-v-2012` for model year 2012; `JM1NC` Miata; `KL4` Encore, a guess); an unknown VIN still gets its own folder `db-<last 6 of VIN>` and runs on the default profile. The first time a model is seen, it adopts the old per-profile folder (`db-mazda-nc`, ...) if that exists and nobody claimed it, so existing recordings stay with that car; a second car of the same model gets a new folder. If the car does not answer the VIN request, the run goes to `db-unidentified` (never into a known car's database). The VIN is also in the log. The "Cars (garage)" button opens a list (newest seen first): nickname (Rename), profile, VIN, model year, first and last seen, folder size, and a mark on the car being recorded. Each recording start writes a `vin: <VIN>` marker to that car's database. Not done: the triplog phone's car chips still use fixed profile ids; no way to merge or delete a car.
