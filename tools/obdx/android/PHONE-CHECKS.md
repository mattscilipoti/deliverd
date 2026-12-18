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
18. [ ] **"listening" rename.** With the adapter in range and the car off, the notification reads "on, listening (not recording)" and the
    bar still reads "CONNECTED: LISTENING FOR THE CAR" (or "CAR QUIET" after 10 min); Look now does nothing then, as before.
20. [ ] **One adapter, by a recording** (needs a vehicle). With auto start on, the adapter appears and the recorder connects to it (VIN read as
    before). Compared without regard to case (fixed 2026-12-11 after the first settings build). If it will not connect, the log says "the chosen adapter … is not in range": tell me, the scan filter may need loosening.
21. [ ] **Verification follows the model year.** The Elantra (2014) and the Miata (2012) still show "partly verified" on the bar and in Diagnostics. A vehicle
    with another year (a Prius v 2012, or add a hand vehicle with no year) shows "not verified" with "model year … the checks were made on …".
    The "Add a vehicle by hand" list names dialects without years ("Toyota Prius v", …).
23. [ ] **Ticking the auto start box releases the adapter** (2026-12-14). With a run going (or a hold-off from a Stop), tick the box: the run stops, the status line says "auto start ticked: recorder stopped, no connection held, hold-off cleared", and Android's picker lists the adapter. `autostart.log` has the line "auto start ticked: released any hold". Nothing then starts by itself until the adapter leaves and returns (or you press Start).
24. [ ] **Back up to the laptop now and then:** `./backup-phone.sh`, with the recorder stopped.
25. [ ] **Look now shows a try under way** (branch `recorder-publish-try-under-way`, 2026-12-17; needs the phone, not a vehicle). Start the recorder with
    the adapter out of range, so the bar reads "ADAPTER NOT FOUND, next look in …". Press Look now: for about 8 to 12 s (the scan) the bar reads
    "LOOKING FOR THE ADAPTER… trying now", then "ADAPTER NOT FOUND, next look in 30 s" with `try` one higher. The same at the end of an automatic
    countdown. Diagnostics shows "looking now: you pressed Look now", "wake requested" and "no adapter (…); next try in …".
26. [ ] **Look-now triggers after the receiver became not-exported** (branch `obdx-android-hardening`, 2026-12-17; needs the phone). The recorder must
    be searching (bar "ADAPTER NOT FOUND") and the last automatic trigger more than 60 s ago (opening the app counts as one). Plug in a charger:
    Diagnostics shows "looking now: the phone started charging". Connect a classic Bluetooth device (headphones): "looking now: Bluetooth connected
    to <name>". Neither fires: the receiver change is the first suspect (revert commit "LookSoon receiver is not exported"). Overlaps item 9.
27. [ ] **Typed odometer still anchors the guess** (branch `obdx-android-hardening`; needs a vehicle, the recorder running on a real car, not the
    simulated one). In triplog type an odometer and save: the logger records the marker "odometer typed: N mi" and the estimate carries on from it.
    The new limit (0 to 2,000,000 mi, refused as ok=false) cannot be tried from the phone: `adb shell content call` is refused by the permission.
28. [ ] **The "type the odometer" notice is orange and bold** (branch `odo-no-source-notice`; triplog phone, no vehicle needed). With the logger not
    recording (or choosing the Miata, "has no odometer source yet"), the line under the Odometer box is dark orange and bold; after an estimate or a
    reading arrives it is grey and normal again. Readable in daylight and with TalkBack.

## Confirmed

- 2026-12-12: the AGP 9.5.3 / Kotlin 2.5.0 / Gradle 9.9.3 builds of both phone apps (logger and triplog) run on the phone and "look good" (user, after installing them; no detail given on which screens were tapped).
- 2026-12-11: backup is on for both apps (ALLOW_BACKUP in the package flags; `bmgr backupnow` ended "Success" for `obdx.logger` (15.9 KB: only the small files, as the rules say) and `triplog.phone` (425 KB)). A restore has not been tried.
- 2026-12-11: Auto start log screen, the three-group menu, and the Back buttons on Auto start log and Diagnostics look right (user).
- 2026-12-11: footer on the main screen shows the build line (user). Settings carried over to the one file with every value, and the one migration line in the log (read over adb, build installed 13:46).
- 2026-12-11: odometer permission is granted to the installed triplog (`obdx.logger.permission.ODOMETER: granted=true`, read over adb); `adb shell content query` is refused. Still to look at: triplog's odometer panel (item 16).
- 2026-12-11: Elantra bar reads "partly verified" while recording (user).
- 2026-12-11: auto start after a delivery stop works on the Elantra: VIN read on try 1, sessions 24 and 25 recorded (log and database read).
- 2026-12-10: Elantra VIN read on try 4 (34 s after the adapter appeared); retries work.
- 2026-12-11: TalkBack on the main screen "seemed ok" (user).
