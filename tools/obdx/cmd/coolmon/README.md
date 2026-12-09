# coolmon: Prius v cooling-system monitor

A terminal monitor for the 2013 Prius v (1.8 L 2ZR-FXE) engine and inverter cooling systems, for the
test drive after a coolant service and for everyday driving. It lives in the obdx module and talks to the
same Veepeak OBDCheck BLE+ adapter. It only reads: it never clears trouble codes.

Build with `tools/obdx/build.sh` (makes `dist/coolmon-linux-amd64`). Run on the host (needs BlueZ), ignition ON or READY.

```
coolmon -service engine -miles 261919     post-service test drive (cold sampling, report at the end)
coolmon -service both                     mileage is read from the car (CAN ID 611) when -miles is omitted
coolmon                                   ordinary driving (normal sampling; baselines build up)
coolmon -sim climb -simx 10               simulated car: normal | climb | dropout (no Bluetooth needed)
coolmon -discover -note "cold, parked"    probe the hybrid ECU for inverter data (see below)
```

Keys: `1`-`4` or `tab` (Dashboard, Trip graph, Events, Limits), `w` the car's own engine warning is on,
`i` the hybrid-system warning is on, `m` mute, `q` finish and write the report. The driver never needs to press anything:
levels are shown large, spoken (spd-say, espeak-ng, espeak or say if installed; the terminal bell otherwise).

Files in `~/.local/share/obdx/coolmon/`: `<session>.jsonl` (every reading with its timestamp, alerts, codes, link events),
`<session>-report.md`, `baselines.jsonl`, `inverter-pids.json` (yours), `discover-*.log`.

## What it does (and the limits, stated first)

- **Engine coolant** (`0105` on 7E0 [verified on this car, OBD-NOTES.md section 3]), with rpm, speed, load, intake air, and ambient (`0146`, hybrid ECU).
  Levels 1-5 with the driver text from the brief. Level 5 = 221 F (105 C) on two consecutive readings, or `w`.
  Temperatures list the primary unit first, then the other in parentheses, and only the primary unit where space is tight. The primary unit defaults to Fahrenheit and is set in `~/.config/obdx/config.json` (`{"temp_unit": "C"}`); see `../../README.md`, "Temperature units".
- **The rise bands (2/4/6/10 F per min) are provisional heuristics, not Toyota specs.** Flags `-watch -caution -high -urgent` change them.
  Rates are least-squares fits over the real timestamps (10, 30, 60 s). The 60 s fit sets the band and the 30 s fit must still show half of it.
  Context rules: ignored during cold warm-up, engine off and the first 30 s after a hybrid restart; capped at Normal below 176 F and at Watch below 203 F;
  one band lower under heavy load or on a hill; never lower than Watch above 212 F. Because of the 203 F cap, a rise that starts at 180 F
  will not reach Caution until it passes 203 F. That is deliberate, and it is a guess to tune after real drives.
- **Phases:** cold warm-up, warmed-up normal, steady highway, stop-and-go, hill, heavy acceleration, hybrid engine off, hybrid restart.
  The thresholds for these (speed and load limits) are guesses; engine off is rpm 0 and keeps the coolant reading valid, so it is not a sensor failure.
- **Sampling:** the cold/test and normal intervals from the brief are targets. The dashboard shows the actual mean interval, missed, delayed (more than 2x target),
  invalid and stale readings per channel, and Bluetooth drops (it reconnects). When the engine level is above Normal, coolant is polled first and at least once a second.
- **Not available over OBD:** the car's own warning lights and Toyota's engine load beyond `0104`. Use `w` and `i`.
- **Baselines** (`baselines.jsonl`): per-phase means from past sessions, compared on the dashboard and in the report as information only.
  They never lower an alert or override a Toyota value. Ambient temperature is stored but not corrected for.
- **Report:** keeps the three verdicts apart (no abnormal behavior / abnormal behavior / mechanical verification still required) and never calls the
  cooling system healthy from OBD alone. OBD temperatures cannot show that air is out of the system or that coolant circulates correctly.

## Inverter: not verified yet

Findings, 2026-11-10 (sources: our `probe2.log`; one web search of PriusChat snippets, no pages opened):
- The hybrid ECU (7E2) answers service 21. Of the blocks it answered, none is identified as an inverter temperature.
- Forum posts say Gen 2 inverter temperatures are in `21C3` on 7E2. On this Gen 3 Prius v, `21C3` got no reply in our sweep. Other posts put a Gen 3 pump value at `21D7` on 7E0. Neither is confirmed here.
- So **no inverter address is built in**, and the Veepeak is not assumed to support any. `inverter-pids.json` is where a verified one goes:

```json
[{"name": "inv_coolant", "label": "Inverter coolant", "class": "inverter_coolant",
  "header": "7E2", "request": "21XX", "offset": 0, "len": 1, "scale": 1, "add": -40,
  "verified": true, "source": "how it was verified",
  "warn_c": null, "high_c": null, "stop_c": null}]
```
`class` is `inverter_coolant`, `mg1`, `mg2`, `converter` or `pump` (it picks the sampling interval). Limits are optional, and need a `source`
(Toyota manual or a measurement). Without limits an inverter value is shown and trended but never raises above Normal. With `"verified": false` it is shown but not used for alerts.
P0A93 (inverter cooling system performance) in the stored codes raises the inverter level to Caution. `i` marks the factory hybrid-system warning: level 5, stop and shut down.

To find an address: run `coolmon -discover -note "cold, parked"` and again after a drive (`-note "warm"`). It reads every block the hybrid ECU answered in
`probe2.log` plus `21C3` and `21D7` and logs raw replies. Compare the logs: bytes that follow the engine coolant (`0105` is logged each round) or climb with heat are candidates; confirm one
before marking it verified. If you can read the inverter temperature in Techstream or another app at the same time, note it, and I can match bytes.

## Layout
`analysis.go` (series, rates, phases, engine alerts; pure), `monitor.go` (session state, sampling stats, inverter alerts),
`collector.go` (poller, codes, odometer), `elm.go` (frame parsing), `ble.go` (adapter), `sim.go`, `config.go`, `report.go`, `tui.go`, `main.go`.
`ble.go` and `elm.go` duplicate the connection code in `../../main.go`; a shared package is planned.
