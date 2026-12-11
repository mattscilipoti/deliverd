# Phone checks waiting for a vehicle

Things that are built (and tested in Go or compiled) but have not been seen working on the phone with a vehicle.
The user ticks them off when they have a vehicle again; Claude reminds them (see the memory "remind user of open asks")
and moves a ticked item to the "Confirmed" list with its date. After a drive: `./pull-phone-log.sh`, then say so, and
the log (`../archive/phone/autostart.log`) can be read without pasting.

Install first (from this folder): `./install-pixel-debug.sh`. The newest APK has everything below.

## Waiting

1. [ ] **Resolve, by VIN.** Start Auto in a vehicle. The vehicle bar names it, the folder is `db-<last 6 of VIN>`, and the log shows
   `VIN read try 1 of 10 started` then `VIN read on try …`. (Built 2026-12-11, commit `2b2e671`.)
2. [ ] **Resolve, by hand.** Choose a vehicle from the list (vehicle bar → the vehicle) and press Start with no adapter reading its
   VIN. Name and folder are right on the bar and in Diagnostics.
3. [ ] **Wrong vehicle? Stop and choose** (`33c8903`). During a run tap the vehicle bar: "Keep recording" changes nothing; "Stop and
   choose" stops, then the chooser opens. Check the first recording stayed in its folder.
4. [ ] **Verification on the bar before a start.** With a vehicle chosen from the list (not Auto) and nothing recording, the bar's
   second line ends "· partly verified" (or "unverified"). Auto shows nothing until the VIN is read.
5. [ ] **Diagnostics text.** Diagnostics shows the dialect id and fingerprint and the full "checked / not checked" text.
6. [ ] **60 s hold-off.** Auto run in range; press Stop; the adapter appearing again within 60 s does not restart it; after 60 s away
   it does; pressing Start works at once. The log says `hold-off set …` (60 s since 2026-12-10).
   Seen in the log 2026-12-11: after Stop at 11:18:52 the adapter appearing 11 s after it went away was held ("away 11 s of 60 s"), and a hand
   Start at 11:29:10 cleared the hold and started. Not yet seen: an appearance after 60 s away starting by itself.
7. [ ] **Stale flag.** After the app is killed mid-run (an install over a run), the next "adapter disappeared" line says
   `dropped a stale 'started by auto start' flag` and nothing is stopped by mistake.
8. [ ] **Hand-added vehicle.** Add a vehicle with no VIN (＋ Add a vehicle by hand), start and stop it; its own folder, amber line
   under the bar.
9. [ ] **Odometer fallbacks and look-at-once triggers** (README, "what has not run"): the odometer line when the car is off; the
   look-now triggers when the adapter appears or the screen turns on.
10. [ ] **Check car** (menu) on a real car, including closing the link afterwards (the next Start connects at once).
11. [ ] **TalkBack on the dialogs:** vehicle chooser, add-by-hand dialog, "Wrong vehicle?" dialog.
12. [ ] **Miata:** one drive with auto start; the log has no "gave up" and sessions appear under `db-221379`.
13. [ ] **A real stop-and-return with the 10-try log** (try "n started" lines): park, walk away until the adapter goes, return, start;
    pull the log.

14. [ ] **Check car, then Start at once** (the one start-race case with no unit test): after Check car finishes, press Start straight away;
    it connects and records (the Check closes its link).
15. [ ] **Everything still works after the rules moved** (2026-12-11 refactor, `StartRules.kt`): one auto start, one Stop, one auto start
    again, and the log lines read as before ("adapter appeared", "hold-off set", "not starting: held…").
16. [ ] **Odometer permission** (needs the phone, not a vehicle). Install the logger first, then triplog (`triplog/phone/android`, same install steps as
    before). In triplog the panel still gets the odometer or the estimate, as before. From the host, `adb shell content query --uri
    content://obdx.logger.odometer/estimate` is now refused ("Permission Denial"). If triplog shows "The obdx logger did not answer", the
    permission was not granted: reinstall triplog after the logger.
17. [ ] **Footer.** The main screen ends with "app built <local> (<Z>) · core src …, commit …" under the Start/Stop row, readable and not
    hiding a button, also with a large font; the built time is the one in `./install-pixel-debug.sh`'s APK line.
18. [ ] **"listening" rename.** With the adapter in range and the car off, the notification reads "on, listening (not recording)" and the
    bar still reads "CONNECTED: LISTENING FOR THE CAR" (or "CAR QUIET" after 10 min); Look now does nothing then, as before.
19. [ ] **Settings carried over** (needs the phone only). After installing this build and opening the app once: the auto start box is still ticked,
    the vehicle choice on the bar is what it was, Databases/Lights still show the last car, and `./pull-phone-log.sh` shows one line
    "settings: moved the saved choices from four preference files into one (adapter …)", once, not on later starts.
20. [ ] **One adapter, by a recording** (needs a vehicle). With auto start on, the adapter appears and the recorder connects to it (VIN read as
    before). Compared without regard to case (fixed 2026-12-11 after the first settings build). If it will not connect, the log says "the chosen adapter … is not in range": tell me, the scan filter may need loosening.
21. [ ] **Auto start log screen.** Menu → "Auto start log": lines newest first with local and Z times, the "settings: moved…" line among
    them; the text can be selected; it updates while open.
22. [ ] **Menu.** ☰ shows three groups separated by lines (Vehicle, Recorder, Records), each alphabetical, every entry still opens what it did
    (Check car is dimmed while recording, Simulate car ticks, Background use is dimmed once allowed). Text readable with a large font.
23. [ ] **Back buttons.** Auto start log and Diagnostics each have a "← Back" button at the top (like Vehicles, Databases and Lights) that closes
    them; TalkBack reads it as "Back".

## Confirmed

- 2026-12-11: Elantra bar reads "partly verified" while recording (user).
- 2026-12-11: auto start after a delivery stop works on the Elantra: VIN read on try 1, sessions 24 and 25 recorded (log and database read).
- 2026-12-10: Elantra VIN read on try 4 (34 s after the adapter appeared); retries work.
- 2026-12-11: TalkBack on the main screen "seemed ok" (user).
