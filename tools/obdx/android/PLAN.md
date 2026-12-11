# Plan: the obdx logger, vehicle by vehicle (rewritten 2026-12-11)

Replaces the "Proposed direction" of the 2026-12-05 review. Terms settled 2026-12-09 (see Terms). Phase 1 and the start-reliability
work are built (not all run on the phone, see the README's dated notes); Phases 2 to 4 are open.

## The model (one idea, three things)

| Thing | What it is | Where it lives | Changes |
|---|---|---|---|
| **OBD_dialect** | What to read and how to translate it for a *group* of vehicles that read OBD the same: adapter start-up, channel plan, decoders, voltage thresholds. | Go: `dialect` package | When we learn something about the group |
| **Vehicle** | One physical vehicle, by VIN (or added by hand when it has none): nickname, make/model/year, which dialect it uses, its own database folder. | Go: `mobile/garage.go` (`garage.json`) | Each time the VIN is read; the person renames it |
| **Stint** | From Start (or the adapter appearing) to Stop: one vehicle + the dialect used + the adapter link. Holds zero or more sessions. | Kotlin `AppState` today; a single `ActiveVehicle` value is Phase 2 | Every Start |

Rules (all built unless marked):

1. **Data is per vehicle, always.** Folder `db-<last 6 of VIN>`, `db-manual-<n>` (no VIN) or `db-sim`. Old folders named for a dialect
   (`db`, `db-prius-v`, `db-mazda-nc`) are copied once to the vehicle's folder; the old one is kept until the person confirms (Databases).
2. **A dialect is matched from the vehicle's identity**, never chosen from a list, never defaulted: the offline VIN table (`dialect.ForVIN`,
   longest prefix wins, a year-listing dialect beats an any-year one), else `generic-obd2`. A vehicle already in the garage is re-matched when the table improves (`Rematch`). Not built: matching on the decoded make/model (NHTSA).
3. **Dialects say where they apply and what is known** (`Match{VINPrefixes, Years}`; `Odometer` names the source or is blank; `Verified` is a level plus what was and was not checked, shown on the vehicle bar and in Diagnostics). There is no default dialect: `Get("")` is an error, and the laptop tools keep their own `-vehicle` default (prius-v) in `main`. No `Version` field: the fingerprint (rule 4) moves when the plan does, so no number is kept by hand.
4. **Which dialect a vehicle uses is stored on it and shown.** Every session's note carries `dialect <id> <fingerprint>` (the fingerprint moves when the start-up, thresholds or plan change), and Start writes a `dialect` marker.
5. **Vehicle facts are not dialect facts.** (Built 2026-12-11.) A dialect's name has no year or trim ("Toyota Prius v"); a vehicle's default name is its model year from the VIN plus the dialect's name ("2013 Toyota Prius v"). `prius-v-2012` and `prius-v-used` are gone: a 2012 Prius v is a `prius-v` vehicle, and a car being looked at is a vehicle with its own folder. A dialect says which model years it was *checked* on (`Verification.Years`), so a vehicle of another year is shown as not verified instead of borrowing the claim. A test keeps years and "bought/used" out of dialect names and notes.
6. **A vehicle may have no VIN** (added by hand: name, dialect, year). The person starts and stops it; the screen says so in amber. Any vehicle in the garage can also be chosen from the Vehicle list and started by hand without a VIN read (for one whose VIN will not read); Auto is the only choice that starts by itself.

## Done (see the README's dated notes and `git log` on branch `obdx-logger-vehicle-model`)

- Phase 1 (Go): `dialect` rename, `ForVIN`, vehicle ids and folders, legacy-folder copy and confirm, `Rematch`, hand-added vehicles (`AddManual`, `AttachVIN`), dialect label and marker, Check with Auto reads as generic.
- Kotlin: Vehicle list = Auto + every vehicle + "Add a vehicle by hand"; Vehicles screen; Databases shows old copies; auto start always means Auto.
- Start reliability (2026-12-11): the VIN is tried ten times over 160 s (it took 34 s on the Elantra); a failed read no longer holds auto start off; Stop holds it off for 60 s, only while the adapter is in range; `files/autostart.log` records every decision; times show local and Z (`Clock`).

## Still open

- Screen: the vehicle is still named in several places; no TalkBack run yet.
- `OdometerProvider` now needs the `obdx.logger.permission.ODOMETER` permission (2026-12-11, not yet seen on a phone); Kotlin tests cover only the plain-Kotlin rules (start gate, adapter rules, clock), not the service, the screens or Bluetooth.

## Phases (each ends with tests passing, an APK built, and a short phone checklist)

**Phase 1: Go model.** Built, including `Resolve` (2026-12-11).

**Phase 2: one start path in Kotlin.** Built 2026-12-11, not run on a phone:
- `ActiveVehicle` (id, name, dialect, folder, VIN, by-hand, simulated) is published with the engine under one lock and cleared with it; the old `AppState` fields (`vin`, `carName`, `manual`, `vehicleId`, `vehicle`, `folder`, `simulated`) are read-only views of it, so the screen never sees an engine without its vehicle.
- "Started by the adapter" is kept in the settings file (`AutoStart.startedByAdapter`), and every stop and every start by hand clears it (before, a run you started by hand after an auto start was stopped when the adapter left).
- A Start waits (at most 15 s) for the last engine to finish closing (`AppState.waitForClose`); the link is closed after Check and after a failed VIN read.
- Kotlin unit tests for the start race and the adapter rules built 2026-12-11 (`./gradlew :logger:testDebugUnitTest`); the Check-then-Start case needs a vehicle (PHONE-CHECKS.md).

**Phase 3: the screen.** First part built 2026-12-11, not seen on a phone: the main screen scrolls (title and Start/Stop fixed), one short line under the state bar (tap for the explanation), build lines, readings and log on a Diagnostics screen, readings as label + unit (°F first) + age from Go, the back-off numbers from the status, dp sizes, 48 dp targets, a stage announcement for TalkBack. The same dp and 48 dp pass is done on Vehicles, Databases and Lights. The single Vehicle row is built (the vehicle bar is the chooser; "how verified" waits for the dialect's `Verified` field). "Wrong vehicle? Stop and choose" is built (tap the bar during a run; one confirmation; nothing recorded is moved or deleted; not run on a phone). Left: a fuller TalkBack run, and what to do with data already recorded under the wrong vehicle (a move or merge needs its own decision).

**Phase 4: tidy.** Built 2026-12-11 (not run on a phone): one settings object (`AppSettings`, one file "settings", instead of four; named `AppSettings` because `android.provider.Settings` is imported in the screens), one adapter address (with auto start on, only the chosen adapter is connected to), a permission on the odometer provider, Kotlin unit tests for the plain rules and the settings migration. Left: tests for the screen model (none: the screens are not separated from Android yet).

**Ongoing: adding a vehicle group.** Capture (`-probe`, supported-PID lists) → a numbered section in `OBD-NOTES.md` → a dialect with only what differs → say what was actually checked, never more.

## Terms (settled 2026-12-09)

- **OBD_dialect** ("dialect" where short is clearer; Go package `dialect`): the rules for a group of vehicles that read and translate OBD the same way. Starts narrow (one per make/model/generation) and widens when two turn out identical. Replaces *profile*, *family* and *module*.
- **vehicle**: one physical vehicle, by VIN. Replaces *car* everywhere.
- **stint**: from Start (or the adapter appearing) to Stop, the adapter leaving (auto-started only) or a vehicle switch. Committed to one vehicle and its dialect; mostly spent waiting.
- **session**: one engine-awake stretch inside a stint (usually one drive).
- The recorder state *watching* became **listening** on 2026-12-11 (Go: `recorder.Listening`, state string `"listening"`; screens, docs). Old recordings never stored the state, so nothing to migrate.

## Decisions (answered 2026-12-09, and since)

1. Start narrow, widen as vehicles are found to read OBD the same. 2. Vehicles without a VIN are allowed; the screen must say plainly that the person starts and stops them. 3. Legacy folders are copied, and the old one is kept until the person confirms. 4. Match on the offline VIN table by default; the decoded make/model is a later step.
5. (2026-12-11) One physical vehicle is one vehicle: a Miata whose VIN reads is not added by hand a second time; it is chosen from the list when its VIN will not read. 6. (2026-12-11) The Stop hold-off is 60 s; the VIN is retried for 160 s before giving up.
