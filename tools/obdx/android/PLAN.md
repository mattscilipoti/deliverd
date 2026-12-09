# Plan: the obdx logger, car by car (updated 2026-12-09)

Replaces the "Proposed direction" of the 2026-12-05 review. Status: proposed; the terms and the open decisions at the end are
the owner's to settle before code is written.

## The model (one idea, three things)

| Thing | What it is | Where it lives | Changes |
|---|---|---|---|
| **Module** | What to read and how to translate it for a *group* of cars: adapter start-up, channel plan, decoders, voltage thresholds, odometer source, what is verified. | Go: `profile` package (renamed, see Terms) | When we learn something about the group |
| **Car** | One physical car, by VIN: nickname, the make/model/year read from it, which module it uses, its own database folder, its odometer anchor. | Go: `mobile/garage.go` (`garage.json`) | Each time the VIN is read; the person renames it |
| **Run** | One recording: a car + the module that was used + the adapter link. | Go, published to Kotlin as one immutable value | Every Start |

Rules that follow:

1. **Data is per car, always.** Folder `db-<last 6 of VIN>`. Two Priuses are two cars with two folders and one module. A
   module never owns data; no module id appears in a folder name (this retires `db`, `db-prius-v`, `db-mazda-nc`).
2. **A module is chosen from the car's identity, never from a list, never defaulted.** Identity is year + make + model, from
   the VIN. Order: (a) the offline VIN table (first characters + model-year character), which needs no network; (b) the
   decoded make/model from NHTSA vPIC, already built (`vindecode`, "Look up model", confirmed first, model part of the VIN
   only). No match, or no VIN: the **generic** module (standard channels only). `profile.Default` is deleted.
3. **Modules are layered and say where they apply.** A module declares `Match{Make, Model, Years, VINPrefixes}` and may
   `Extends` another (generic → Toyota Prius v → Prius v 2012 differences). A fix to a base reaches everything built on it.
   `Family` (never read by code today) is replaced by `Extends`.
4. **Which module a car uses is stored on the car and shown.** It is re-matched when the module table improves (an Elantra
   recorded on generic moves to the Elantra module on its next start) and the person can override it on the car's card.
   Every session records the module id and its version as a marker (like `build`), so analysis knows what plan produced it.
5. **Car facts are not module facts.** "Bought 2026-12-03", "used car being checked" and "own database" leave
   `prius-v-2012` and `prius-v-used`; those become cars (nickname, notes). The 2012 Prius v is the Prius v module plus a 2012
   year note.
6. **A car may exist before its VIN is read** (the owner knows it is the Miata and the VIN will not answer). The person
   adds it by hand in Cars, picking make/model/year; it gets a folder at once and a VIN later, when one is read.
   This is what replaces the "choose the car in the Vehicle list" dead end.

## Done since the 2026-12-05 review (checked in code 2026-12-09)

- No saved choice means Auto; a VIN that matches no module records on `generic-obd2`, never the Prius (6d11593).
- Hyundai Elantra module, with a verified protocol, VIN and PID lists (a21dc7c, a79d820 removed a duplicate and a test now
  checks that ids are unique).
- Look up model (vPIC) with only the model part of the VIN sent, INTERNET permission for that alone (3241456).
- Cars cards readable (dark text), Lights screen, Release adapter, odometer estimate shared with triplog.

## Still open from the review (nothing below has been fixed)

- Auto-start still uses the Vehicle list's saved choice ([AutoStart.kt:97](logger/src/main/kotlin/obdx/logger/AutoStart.kt)): a car other
  than the one chosen is recorded under it. **Phase 2 fixes this.**
- Check car passes `"auto"` to `Mobile.check` ([MainActivity.kt:289](logger/src/main/kotlin/obdx/logger/MainActivity.kt)); the Go side returns "unknown profile".
- `AppState` fields are still published one by one after the engine (a simulated run can show as real for a tick).
- Manual choice still writes to `db-<module>`: one physical car can end up with two folders.
- The main screen still does not scroll; text sizes, TalkBack labels, dp padding, hardcoded 10 min/5 s/30 min/10 s,
  temperatures in °C in the readings list, and the log/status duplication.
- `autoStarted` is in memory only; Stop is asynchronous (a quick Start can overlap the old close); the BLE link is not closed after a failed VIN read or a Check;
  `OdometerProvider` is exported without a permission; no Kotlin tests.

## Phases (each ends with Go tests passing, an APK built, and a short phone checklist)

**Phase 1: Go model (no screen change).**
- Terms settled, then rename (see Terms). Module gets `Match`, `Extends`, `Version`, `Odometer` (source or none), `Verified`
  (none/partly/verified, and what). `carcheck`'s odometer test (`Powertrain == Hybrid`) reads the module, not the powertrain.
- Move the VIN→module table out of `mobile/garage.go` into the modules (one place to add a car group).
- `garage.Car` gets `Module`, `ModuleVersion`, `Manual bool`; `register` stops adopting by profile folder: legacy folders are
  claimed once by an explicit migration (`db` → the 2013 Prius v's VIN when it is read, with the owner's say-so), then folders are only `db-<vin tail>`, `db-manual-<n>` or `db-sim`.
- `mobile.Resolve(dir, link) → Run` does identify + match + folder in Go; `Start` takes a Run. A start without a Run is an error.
- Tests: match by prefix, by year, by decoded make/model; two Priuses get two folders; unknown → generic; no VIN → no run;
  re-match upgrades generic → Elantra without moving the folder; the module marker is written.

**Phase 2: one start path in Kotlin.**
- `RecorderService` only supplies the transport and publishes the `Run` atomically with the engine. Auto-start, sticky
  restart and Start all mean "Auto": read the VIN or record nothing (and hold off, tell the person which car to add). The
  spinner no longer feeds the service.
- Fix Check car (it reads the car's module, or runs on generic), the async Stop overlap, the persisted `autoStarted`, closing
  the BLE link (add `close` to the Link type and call it after Identify, Check and Stop).
- Kotlin test or written checklist for the start race (lesson 5).

**Phase 3: the screen.** One **Car** row replaces the Vehicle list and the auto-start duplicate: it shows the car's name, its
module and how verified it is ("Prius v 2013 · verified"), and opens Cars. Main screen scrolls; one state bar with one short
line; build lines, log and readings go to a Diagnostics screen; readings come from Go as name, value, unit, age, °F first;
timer settings come through the status. Accessibility pass (descriptions, live region on stage change, dp, 48 dp targets).
The car list stays locked while recording except one confirmed "Wrong car? Stop and switch".

**Phase 4: tidy.** One `Settings` object instead of four preference files; one adapter address; a permission on the odometer
provider; Kotlin unit tests for the screen model.

**Ongoing: adding a car group.** Capture (`-probe`, supported-PID lists) → a numbered section in `OBD-NOTES.md` → a module that
`Extends` generic with only what differs → `Verified` set to what was actually checked on the car, never more.

## Terms (settled 2026-12-09)

- **OBD_dialect** ("dialect" where short is clearer; Go package `dialect`): the rules for a group of vehicles that read and translate
  OBD the same way. Replaces *profile*, *family* and *module*. Starts narrow (one per make/model/generation) and widens when two turn out identical.
- **vehicle**: one physical vehicle by VIN. Replaces *car* everywhere, including the screen and the docs.
- **stint**: the period from Start (or the adapter appearing) to Stop, the adapter leaving (auto-started only) or a vehicle switch, during which the
  logger is committed to one vehicle and its dialect. Mostly spent waiting; holds zero or more sessions. In code, the `ActiveVehicle` value (vehicle + dialect + folder) is set at the
  start of a stint and cleared at its end.
- **session**: unchanged: one engine-awake stretch inside a stint (usually one drive).
- The recorder state *watching* is renamed **listening** (the screen already says "LISTENING FOR THE CAR").
- Where this file says "module" or "run" above, read dialect and stint.

## Decisions (answered 2026-12-09)

1. Start narrow, widen as vehicles are found to read OBD the same. 2. Vehicles without a VIN: yes, and the UI must say plainly that the person presses
Start and Stop themselves (nothing starts or stops by itself for them). 3. Migrate the legacy folders, keeping a copy until the owner confirms. 4. Match on the decoded make/model
when the person has looked the vehicle up; the offline VIN table is the default.
