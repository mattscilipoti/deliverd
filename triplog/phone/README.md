# triplog phone app

Dead-simple trip logging on the Pixel: pick an action, check, confirm. Tapping an action opens a review panel with the vendor, the odometer (asked from the obdx logger; it fills in when the reading arrives, about 5 s) and the time (the moment of the tap), all editable, in that order (the likeliest to need a change first; the voice walk visits them in the same order); Save writes the entry (a tall green button standing to the right of the fields, in every action's panel), Cancel (under the fields) drops it. The odometer cannot be trusted to arrive, so nothing is saved until you confirm, and a blank odometer is allowed. Pay and notes are added afterwards by tapping an entry in the list. Words follow `../GLOSSARY.md`: the screen says "shift"; the stored record is still core's `Session` (the pending rename).

## Layout
- `phone.go` (Go, package `tripphone`): `LogJSON` (what the screen uses), `Log`, `LogAt`, `Undo`, `SetLocation`, `SetOdometer`, `UpdateEntry`, `EndShift`, `State` (JSON), on
  top of `../core` (same records and SQLite schema as the TUI). Bound with gomobile. A missing number is NaN and stays
  blank; `Log` refuses an odometer lower than the last reading, `LogAt` (what the screen uses) stores what it is given.
- `android/app` (Kotlin, plain views): `MainActivity` (the screen), `Gps` (a fix for each entry, best effort),
  `OdoSource` (reads the logger's provider).
- The odometer comes from `tools/obdx/android/logger`, whose `OdometerProvider` serves
  `content://obdx.logger.odometer/latest`, readable only with the logger's permission `obdx.logger.permission.ODOMETER` (this app declares it; the logger grants it to this app's signing key only). Install the obdx logger first, then this app; an app installed before the logger knew the permission needs reinstalling (an update is enough). The OBD adapter takes one Bluetooth connection and the logger owns it.

## Behaviour
- The first Save starts a shift; "End shift" ends it and asks for the end odometer (the live reading, else the logger's estimate for the car, else blank) and what the whole shift paid (stored on the session as `PayCents`; summaries still add up the entries' pay, and History shows both). Undo (6 s bar, or Delete in an entry's dialog) removes an entry and a
  shift left empty.
- The carrier chip (Roadie, DoorDash, Other) is remembered from the last entry.
- The vehicle chips (Prius v, Miata) set the car of the shift (the open shift keeps its own; tapping the other car changes it). When there is no odometer the panel says why, from the logger's `status` call: not installed, not recording, recording a different car, or the Miata (no source yet).
- No live reading (Elantra, Miata, Buick, logger off, or none within 25 s)? The panel fills the logger's **estimate**: the newest odometer read from the car or typed in, plus the miles driven since from the recorded speed (`/estimate` on the provider, from `mobile.OdometerInfo`), labelled ESTIMATED with its base and distance. It only counts when the estimate belongs to the chosen car. An odometer you type stays in triplog unless you tick **Also set the obdx logger's odometer to this** (under the odometer, unticked each time): then, with the logger recording that car, the number is sent to the logger (`set_odometer`) as its new anchor. If it cannot be (the logger is not recording that car, or the box is empty), nothing is saved and a red message says why. The estimate runs low if the car was driven with the recorder off.
- Review panel: the time is the moment of the tap (change it if you like; a time ahead of now counts as yesterday's). The odometer is a reading under 15 s old, or else a fresh read is asked for (`readOdometerNow`, through the provider's `read_now` call) and fills the box when a reading taken after the tap arrives (about 5 s; none within 25 s says so and leaves it blank). Typing in the box stops the fill and is saved as typed (a lower number than the last reading only warns). Back closes the panel.
- Per action (the panel shows only what applies): **pickup** has an optional pay; **delivery** has an optional expense (a list of toll, parking, other, then an amount); **cancel** has an optional reason (a list: customer, no-show, unavailable, closed, address, other). Every action has an optional note, which is also where a cancel's reason can go in your own words. A reason is stored on the entry's reason field, the note on its note field.
- Voice (`Speech.kt`, parsing in `voice.go` with tests): when the panel opens, the microphone walks the fields in order. Speak the value, or tap Skip (a narrow button beside Save with its label turned sideways, shown only while the walk runs), or say "skip" (or "skip it", "okay", "next", "default", "that's fine", "keep it"... any short phrase with such a word) to keep what is there; on the vendor and note fields only exactly "skip" counts, so a store called "Goodwill" is safe, "clear" to blank the field, "save" or "cancel" at any time. A field that already has a good value (the time; the odometer once it has arrived) is accepted after 3 s of quiet, an empty one gets 7 s and one retry, then the walk moves on and leaves it blank. The highlighted field is the one being asked; "Skip ▸" does the same by tap; touching a field to type stops the walk; "Voice on/off" turns it off for good. After the last field it waits for "save" or "cancel". It understands "2:05", "two oh five", "five thirty pm", "262,335", "seven fifty", "twelve dollars and fifty cents", "no show". A cancel reason that is not on the list is stored as "other" with your words in the note. Vendor names are matched to known ones ("cvs" is "CVS"). Hard recognizer errors stop the walk with a message instead of skipping fields.
- Vendor: autocomplete, in the panel (and in an entry's dialog). A typed vendor takes the spelling in use ("cvs" becomes "CVS", as in picr). Suggestions are the vendors logged here, most used first, plus the vendors of gigs picr recorded in the same database (`gigs` table). picr's own vendor history is not on the phone: gigs will bring its vendors once they reach the phone (sync, on hold).
- Car: the chips are Prius v, Miata, Elantra, Buick and **Other** (any car without a chip). When the obdx logger is recording a car, its chip is selected for you; a car with no chip of its own selects Other and the shift is written with the logger's name for the car (its status call `car_name`, the garage's name or nickname, such as "2011 Mazda 3"), so triplog needs the logger build that sends it. Picking Other by hand, with the logger not recording, writes "Other". Other has no live odometer read, but its estimate is used: the logger's newest read or typed odometer for the car it is recording, plus the miles driven since (a car with no base has no estimate: type the odometer and tick the box to give the logger one). A car with a chip: that chip is selected for you (green, labelled "(auto)", with a line under the chips saying so). Tap another car to choose it yourself; that holds until the logger's car changes (or it stops), then auto resumes. A logger that is silent, not recording or on its simulated car changes nothing. The Prius v maps to the logger dialect `prius-v` (it was `prius-v-2012`, removed from the logger on 2026-12-11, so its odometer never matched).
- Top summary and the same line under the review panel's buttons (one line, no "Shift" label): shift time, miles, pay, then `Pn Dn` (for example `P4 D3`), the shift's pickups and deliveries so far.
- GPS: taken at the tap (Android's last fix, under 2 minutes old; with none, a current fix is added while the panel is open or after Save). No permission or fix leaves the location blank.

## Tests
- Go: `go test ./...` here (`phone_test.go`, `voice_test.go`, `contract_test.go`: the lists the screen reads, the no-op and error paths).
- Kotlin: `cd android && ./gradlew :app:testDebugUnitTest`. `ScreenRules.kt` holds the screen's rules that need no Android (fields per action, number and time reading, odometer freshness, the wording when there is no odometer); `MainActivity` calls it, and `app/src/test` tests it. Nothing that draws the screen or talks to the phone is tested yet.

## Build (in the devcontainer)
`./build.sh` does all of it (Go tests, core, APK; `--logger` adds the obdx logger APK, `--install` runs adb on the host, `--no-test` skips the tests). On the host (phone on USB), `./install.sh` installs the built APKs (`--triplog` or `--logger` for one). By hand:
```
triplog/phone/android/build-core.sh                    # Go side -> app/libs/triplog-core.aar (after any Go change)
cd triplog/phone/android && ./gradlew :app:assembleDebug
```
APK: `app/build/outputs/apk/debug/app-debug.apk`; install with the host's `adb install -r`. Data: `files/triplog.db` in the
app's private folder (debug build: `adb exec-out run-as triplog.phone cat files/triplog.db`).

## History
The ☰ menu (top right of the main screen) has **History**: every shift, newest first, with totals on top (shifts, time, miles, deliveries, pay, expenses, net), and one card per shift (date, time, car, carrier, duration, miles, pay, expenses, deliveries, cancels). Tap a card for the detail: start and end, breaks, odometer start and end, net, per hour and per mile, and every entry in order (vendor, odometer, pay, expense, reason, note). Read-only; the figures come from the core's `Summarize` (`App.History`, `App.SessionDetail`). Miles are the odometer range, so a shift with fewer than two readings shows "— mi".

## Accessibility (reviewed 2026-12-07)
- Secondary text is `#4A4A4A` (8.9:1 on white; the old grey was 3.5:1, under the 4.5:1 minimum) and at least 13 sp. The odometer label (22 sp bold) and value (48 sp bold, boxed) are the largest items in the panel.
- A chosen chip (carrier, car, kind, reason) shows a check mark and bold type as well as colour, and says "selected" to TalkBack.
- Not yet checked with TalkBack on the phone, nor at the largest system font size.

## Not done yet
- Never run on the Pixel: first checks are the database opens (modernc sqlite on arm64), GPS fixes, and the provider
  answering while the logger records.
- Getting data off the phone: sync is on hold (see `../tui/HANDOFF.md`); until then, copy the database with adb.
- A notification or Quick Settings tile / widget for logging without opening the app; saving the address with each entry (it is only shown at the bottom now).
