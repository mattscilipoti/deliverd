# Experiments to run with the car

Both are read-only. Rebuild first with `tools/obdx/build.sh`, run from the `deliverd` directory on the laptop (the container has no Bluetooth), and tell me when it is done; the logs are written under `obdx-logs/` in the directory you run from (the repo root), so I can read them directly and you do not need to paste output. **Both are guided: the program tells you what to do to the car and waits for Enter.** Type a note before Enter if you like; type `skip` to skip a step. `flock` keeps the cron jobs from grabbing the adapter while an experiment runs.

## 1. `-capabilities`: how fast is the adapter, and is a header switch cheap?

Settles the 5.9% budget question in `DATA-STORE.md`. About 2 minutes. **Ignition ON, engine off** (press START twice without the brake: first press ACC, second press IG-ON, dash lit and no READY light; the same state as the earlier sweeps), parked anywhere.

```
time flock /tmp/obdx.lock dist/obdx-linux-amd64 -capabilities -note "ignition ON engine off"
```

It sends only AT commands and the read services 01 and 21. It writes `obdx-logs/capabilities-<time>.log` and prints only the prompts. The log has a table of time per command (adapter-local `ATRV`, a header switch, an engine-ECU request, hybrid-ECU requests), the timing of the recorder's two shapes (a 5-request fast cycle and the 9-request hybrid burst), and whether the bus is passively readable. It tells you to put the car in IG-ON, checks that the engine ECU answers (and tells you if not), asks the outdoor temperature in your unit (Enter to skip), then runs. Nothing to do in the car while it runs.

## 2. `-buswatch`: is the bus silent when the car is off, and how soon does it wake?

Sends **nothing** to the car. It listens (`ATMA`) in 1.5-second windows and reads the adapter's own pin voltage (`ATRV`), logging frames seen, which IDs, and volts. When the bus goes from silent to active (or back) it prints a line. The program walks you through the steps; each Enter is logged with the time, so the log shows how soon traffic follows each action. Allow about 90 minutes: the car must sit alone for 30 minutes.

Answers: (a) does the bus go fully quiet after the car is off, and how long after? (b) what wakes it (fob nearby, door, brake pedal, START)? (c) does the adapter voltage change? That decides whether the recorder can wait passively for the car instead of polling.

**Safety.** Parking brake on. Start the engine (READY) only outdoors or in a ventilated place, never in a closed garage; the program reminds you and you can `skip` that step.

**Setup.** Adapter plugged in. Laptop in the car (the adapter has about 10 m of range), lid open, power plugged in or well charged, screen sleep off. Take the fob with you when you leave.

```
time flock /tmp/obdx.lock dist/obdx-linux-amd64 -buswatch -note "wake experiment"
```

**What it asks of you, in order:** car off (Enter); **leave the laptop in the car, lid open**, press Enter as you leave with the fob; the program then waits 30 minutes on its own clock (you cannot type from outside the car; if you come back sooner, press Enter on the laptop). Then it lists the return steps: unlock, open the door, sit and close it, START once without the brake (ACC), START again without the brake (IG-ON), brake and START (READY, outdoors only), turn off. Type each word and Enter as soon as you can after doing it; if you could not type it at the time, put the clock time first (`09:32 unlock`). Type `done` after turning off; it then watches 10 more minutes and finishes by itself. Ctrl-C stops early; the file is already written. If the adapter stops answering (laptop out of range), it says so, does not count that as silence, and stops after about 30 s. `-plain` gives the old unguided mode (watch and log any line you type as a mark).

Every reading is written to `obdx-logs/buswatch-<time>.jsonl` (one JSON line per window, with adapter volts, frames, IDs, and your marks); the screen shows only prompts, your marks, bus changes (`***` lines) and a status line every 5 minutes. Nothing to paste: tell me when it is done. Anything unusual you notice (a light, a fan, a click, the laptop losing the connection) is worth typing as a note before Enter.

**Reading it.** `frames=0` means the bus was silent in that window. A `***` line is a silent/active change. If the bus is silent when the car is off and traffic appears at `unlock` or `dooropen`, a passive wait works and the recorder can sleep until then. If it never goes silent, there is no passive signal and we back off polling instead.

## 3. `-hybridlog`: cold, hot and soak runs, with a reference reading

Reads every block the hybrid and engine ECUs answer, six rounds, about 75 seconds. Run it in IG-ON (START twice, no brake), engine off: cold (parked overnight), hot (right after about 15 minutes of driving), and soak (30 minutes after the hot run). With no `-note` it asks how long the car has been parked and the outdoor temperature. It writes `obdx-logs/hybrid-<time>.jsonl` in the directory you run from.

```
time flock /tmp/obdx.lock dist/obdx-linux-amd64 -hybridlog -rounds 6 -every 5
```

When the rounds finish it **disconnects from the adapter** (the adapter takes one connection at a time) and asks for **reference readings**, one app after another (Dr. Prius, Car Scanner, ...; use whichever you can, and close one before opening the next, since the adapter takes one connection): for each app the clock time you read the values, then one line per temperature as `name value`, for example `MG1 inverter 104`, in your temperature unit, using the app's own names. Include the engine coolant if the app shows it, so I can check the app against the car. A blank line finishes an app; Enter at the "another app?" question finishes the step, or skips it if you answer nothing at first. Open the app on your phone while the laptop prompts wait. The readings are saved as `reference` rows in the same file, with the value in both your unit and Celsius.
