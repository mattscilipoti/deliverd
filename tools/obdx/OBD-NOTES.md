# Reading a 2013 Prius v over OBD: what we've learned

Living notes from the `obdx` experiments, written for another app (and its developer or agent) that will
read vehicle data to give preventive warnings, such as the Gen 3 Prius head gasket issue. Last updated 2026-11-08.

How to read the labels:
- **[verified]** means observed on this car. The source is a log file in this folder.
- **[unverified]** means general knowledge, or something a search snippet said. It has not been tested on this car.
- I have not opened any web page. Everything under "Sources" comes from search-result snippets only.

## 1. Setup that works [verified]

| Item | Value | Source |
|---|---|---|
| Car | 2013 Prius v Three, VIN prefix `JTDZN3EU4D…` (the full VIN was in `probe.log`; its 6-digit serial is redacted there) | `probe.log`, `0902` |
| Adapter | VeePeak OBDCheck BLE+, advertises as `VEEPEAK`, ELM327 v2.2 (a clone firmware) | `probe.log` |
| BLE service | `fff0`: notify `fff1`, write `fff2`. A second vendor service `d0ff-…` also exists and is unused. | GATT table printed by `obdx` |
| Init | `ATZ`, `ATE0`, `ATL0`, `ATH1`, `ATSP6` | `probe.log` |
| Protocol | ISO 15765-4 CAN, 11-bit IDs, 500 kbaud (`ATDP`) | `probe.log` |
| Request IDs | A request to ID `X` is answered from `X+8`. `ATSH<id>` sets it, and it stays set until changed. Reset to `7DF` (broadcast) afterward. | all logs |
| Power state | Ignition ON or READY. The adapter and ECUs answer with the engine off. | all logs |
| Timing | About 0.13 s per request. A silent ID returns `NO DATA` after a short wait. | run durations |

Practical gotchas [verified]:
- The first BLE connect often fails (`No more profiles to connect to`) and works on retry. `obdx` retries up to 4 times.
- The adapter takes one BLE connection at a time. Close any phone app first.
- Replies are text. Multi-frame replies start with `10 <len>` and continue with `21`, `22`, … frames. Reassemble them before decoding. A naive byte search across frames breaks, because the frame counters sit in the middle.
- Reply meaning: `7F <service> 11` is "service not supported", `7F <service> 12` is "sub-function / identifier not supported" (the service exists, that ID doesn't), and `NO DATA` means nothing answered.

## 2. ECUs seen on the bus [verified that they answer; names are guesses unless noted]

| Request ID | Reply ID | What we saw | Likely role |
|---|---|---|---|
| `7E0` | `7E8` | Standard OBD, `21 01`/`21 03` data | Engine ECU |
| `7E2` | `7EA` | Standard OBD, `21 01` data | Hybrid control ECU |
| `7B0` | `7B8` | Service 21 data | Skid control / ABS (a PriusChat post says wheel speed comes from `7B0`) |
| `7C0` | `7C8` | Service 21 (18 IDs) and `1A80/81/87`. Rejects `10`, `22`, `3E`. | Combination meter (unconfirmed for this car) |
| `7C4`, `7C6` | `7CC`, `7CE` | Near-identical service 21 data | Unknown |
| `7D0` | `7D8` | Service 21, ASCII part IDs | Unknown |
| `712` | `71A` | Large service 21 blocks, ASCII `ZVW4…`, many block-style values | Unknown (may be the hybrid battery ECU: unverified) |
| `727`, `724` | `72F`, `72C` | `727` answers service 21; `724` rejects service 21 | Unknown |
| `780`, `784` | `788`, `78C` | Identical-looking `2100` bitmask | Unknown |
| `7A1` | `7A9` | Service 21, values that look like sensor readings | Unknown |

Source: `scan.log`, `probe.log`, `probe2.log`, `sweep3.log`. No response at `7C2`, `7E4`, `7A0`.

## 3. Standard PIDs this car supports [verified, decoded from `probe.log`]

Mode 01 support bitmaps, decoded:
- **Engine ECU (`7E8`):** 01 03 04 05 06 07 0B 0C 0D 0E 0F 10 11 13 15 1C 1F, 21 24 2C 2E 30 31 33 34 3C 3E, 41 42 43 44 45 47 4C 4D 4E 53.
- **Hybrid ECU (`7EA`):** 01 04 05 0B 0C 0D 0F 11 1C 1F, 21 30 31 33, 41 42 46 49 4A 4D 4E 5B, 65.

Useful ones for engine-health trends:
- `0105` coolant temperature (°C = A − 40, so °F = 1.8 × (A − 40) + 32). Both ECUs report it.
- `010C` rpm, `010D` speed, `0104` calculated load, `011F` run time since start, `0146` ambient temperature (hybrid ECU only), `0111` throttle.
- `0106`/`0107` fuel trims (engine ECU).
- `0131` distance since codes cleared: observed 6,670 km on `7E8` and 6,567 km on `7EA` on 2026-11-07 (`probe2.log`). This is not the odometer. The two ECUs differ, which suggests different clear or replace dates.
- `015B` hybrid battery remaining life (hybrid ECU).
- `0121` distance with the MIL on: 0 on both.

Misfire and head gasket data [unverified on this car]:
- Stored and pending trouble codes: mode 03, 07 and 0A. Misfire codes are P0300 to P0304 on a four-cylinder. This car's engine is the 2ZR-FXE.
- Per-cylinder misfire counts are in mode 06 (on-board monitor test results), not mode 01. I have not tried mode 06 here.
- Coolant temperature trends over weeks need comparable conditions. A Prius engine cycles on and off, so only sample when `010C` > 0, the engine has been running for a while (`011F`), and note ambient temperature (`0146`) and speed.

## 4. The odometer: FOUND in a broadcast CAN frame (2026-11-08)

**Where:** the odometer is not available through any OBD request (`01A6`, service 21/22/1A, sessions all failed). It is in a **periodic broadcast frame, CAN ID `611`**, which the OBD port can see passively.

- Frame seen: `611  21 00 00 25 00 03 FC CC` (about 1 frame per second; 3 frames in 3 s).
- **Odometer = bytes 5–7 (0-indexed), big-endian, in miles:** `03 FC CC` = 0x03FCCC = **261,324**. The dash read **261,324 mi** at the same time, so it matches digit for digit. Source: `canmap2.log`, dash note in the same log. Read again with `obdx -odo` (`odo1.log`): 261,324 mi from 5 frames in 4 s, same value. After a drive, `obdx -odo` (`odo2.log`, 2026-11-08 11:06) read **261,326 mi**: +2 mi, so the value tracks driving and counts in whole miles. The dash reading after the drive was not recorded. [verified; whole-mile steps, dash re-check pending]
- How to read it: set the adapter to receive only ID 611 (`ATCRA611`), monitor (`ATMA`) for 3–4 seconds, then stop (a single CR) and parse the last frame. `obdx -odo` does this.
- Whole miles only: the value went 261,324 to 261,326 after a short drive, with no sign of a tenths digit. Still unconfirmed against the dash after the drive, and unit flags are unknown. Check after the next drive. The first byte `21` and byte 3 `25` may be flags; their meaning is unknown.
- The user's note: a used engine was installed, and no cluster swap is known. The broadcast value matches the dash, so the engine swap did not change it.

Why diagnostic requests failed (all negative, [verified]):
- Standard odometer PID `01A6` returns `NO DATA`. Support for 0x60+ stops at `0160` (`probe.log`).
- Service 21 sweeps of `00` to `FF` on `7C0`, `7C4`, `7C6`, `7D0`, `7B0`, `7E0`, `7E2`, `712`, `727`, `780`, `784`, `7A1`.
- Service `1A` on `7C0`: only `1A80`, `1A81` (ASCII `47590`) and `1A87` answer.
- Service `10` (sessions) on `7C0`: not supported (`session.log`).
- Service `22` is unsupported on every ECU found (`sweep22.log`).
- Dead ends: `21E1` on `7C0` first looked like 221,370 km but its last two bytes change between runs. The `60 BA` / `60 BB` pair is a slowly changing value (also in broadcast `63B`), not mileage.

Other broadcast frames (`canmap2.log`) are in the table in section 7. Most are static or slow-changing and unidentified.

For the other app:
- Mileage-based warnings can read the odometer from the car via ID 611. Keep a user-entered fallback in case the frame is not seen.
- Do not use `0131` as a mileage proxy.
- Reading the odometer needs the car awake (ignition ON or READY). The broadcast frame is not requested, so it appears on its own at about 1 Hz.

## 5. Sources: helpful and not helpful

None of these pages were opened. These judgements come from search snippets.

Helpful:
- [PriusChat: Prius v ODB Mode 21](https://www.priuschat.com/posts/2315214): the only Prius v–specific result. It suggests wheel speed on `7B0`/`7B8`, which matched what we saw.
- [PriusChat: Gen IV Prius custom PIDs for Torque](https://www.priuschat.com/goto/post?id=2489140): explains ECU headers, `7F … 11` meaning, and Toyota using mode 21 versus mode 22.
- [GR Yaris forum: reverse engineering PIDs](https://www.gr-yaris.co.uk/threads/reverse-engineering-pids.4680/): a Toyota header table that lists the combination meter at `7C0`. That is a different car, and it has no odometer entry.
- [Toyota Techstream known bugs](https://techinfo.toyota.com/techInfoPortal/staticcontent/en/techinfo/html/prelogin/tsrss/ts_known_bugs.html): Toyota says Techstream's odometer differs from the dash when the car is in km, and the dash is correct.

Not helpful, or too generic:
- A generic "how to read Toyota odometer via OBD2" mechanic-wiki article. The snippet gave no PID.
- Forum threads on Tundra OBD apps and odometer questions. A different platform, and no verified PID.
- Guides on changing the dash between miles and km, the NHTSA TSB document and a Techstream manual summary. Unrelated to reading the odometer.

## 6. Tools and logs in this folder

- `obdx` modes: `-probe`, `-sweep` (with `-hdrs`, `-svc`), `-scan`, `-session`, `-listen`, `-canmap`, `-odo`. Each writes the log named by `-o`, and **overwrites it if it exists**, so give each run its own name. Build with `./build.sh`; run on the host (needs BlueZ), not in the devcontainer.
- Logs: `probe.log` (first full survey), `probe2.log` (phase 2 sweeps), `scan.log` (ECU scan), `session.log` (session attempts), `sweep3.log` (sweeps of the newly found ECUs). All are tied to this car. They are committed; only the VIN serial in `probe.log` was redacted.

### Raw logs available for the other app to review

The user can copy these files to wherever the other app can read them. They are raw evidence, so use them to check the notes above or to find patterns we missed, such as the odometer. The notes are a summary and may be wrong where they say "unverified" or "guess".

| File | What it holds | Captured |
|---|---|---|
| `probe.log` | Init, standard PID chain, VIN, 8 test requests on 9 request IDs, and the `21 00`–`21 FF` sweep of `7C0`. Dash note filled in (`261324`). | 2026-11-07 |
| `probe2.log` | `0121`, `0131`, `1A00`–`1AFF` on `7C0`, and `21 00`–`21 FF` on `7C4`, `7D0`, `7B0`, `7E0`, `7E2`. | 2026-11-07 |
| `scan.log` | Every request ID `700`–`7F7` tried with `0100` and `2100`; only IDs that replied are listed. | 2026-11-07 |
| `session.log` | `10 01`/`10 03`/`10 81` on `7C0`; all rejected with `7F 10 11`. | 2026-11-07 |
| `sweep22.log` | `22 00`–`22 FF` on `7C6`, `712`, `727`, `780`, `784`, `7A1`; all rejected. | 2026-11-08 |
| `listen.log` | Unfiltered 20 s `ATMA` capture; cut short by `BUFFER FULL` (overwritten by a rerun, same result). | 2026-11-07 |
| `canmap.log` | First broadcast map attempt; discovery failed (only 3 IDs). Kept as a record of the failed approach. | 2026-11-07 |
| `canmap2.log` | **Broadcast map: 86 active CAN IDs, 3 s of captures each. Contains the odometer frame (ID 611).** | 2026-11-08 |
| `odo2.log` | `obdx -odo` after a drive: 261,326 mi (+2). | 2026-11-08 |
| `odo1.log` | `obdx -odo` result: 261,324 mi (the dash value). | 2026-11-08 |
| `sweep3.log` | `21 00`–`21 FF` on `7C6`, `712`, `727`, `780`, `784`, `7A1`. Complete (re-run 2026-11-08; ends with `# done`). | 2026-11-08 |

Format notes for reading them:
- Sweep lines look like `21E1 -> 7C8 10 08 61 E1 03 60 BA 00 7C8 21 30 E5 00 00 00 00 00`. The reply is flattened: it has the reply ID, then CAN frame bytes. A first frame `10 <len>` is followed by `21`, `22`, … frames. Reassemble before decoding.
- `7F <service> 11` and `7F <service> 12` are rejections; positive replies start with `<service>+0x40` (`61` for service 21, `5A` for 1A).
- Headings `=== header X ===` and `=== sweep X service Y ===` name the request ID in use.
- `probe.log` had the car's VIN (via `0902`); the serial digits were redacted before the logs were committed (`XX` bytes at the `7E8 22` frame). The rest of the VIN prefix is still there.
- The first lines of each log hold a `# note:` with the dash odometer reading (`261324` mi) at capture time.

## 7. Broadcast CAN IDs seen (ignition ON, stationary; from `canmap2.log`) [verified that they exist; meanings unknown]

86 IDs: 020 024 025 0AA 0B4 0B6 127 1AA 1C4 224 230 232 235 245 247 262 320 32A 351 361 383 387 38E 38F 394 399 39B 3B0 3B1 3B3 3B6 3B7 3B9 3BB 3BC 3BD 3D3 3F9 420 421 423 440 442 443 44D 45C 45F 498 499 49A 49B 49C 49D 49E 49F 4A0 4A1 4A2 4A6 4A7 4A8 4C1 4C3 4C6 4C7 4C8 4DD 610 611 613 616 620 621 622 623 624 626 630 632 633 635 638 639 63B 680 6C0.
- High rate (60 to 250 Hz): `020`, `024`, `025`, `0AA`, `0B4`, `127`, `1C4`, `224`, `230`, `232`, `235`, `245`, `247`, `262`.
- About 1 Hz: the `4xx` and `6xx` groups, including `611` (odometer).
- Changing while stationary: `025` (bytes 4–6 take values `78`, `82`, `6E`), `63B` (last 2 bytes counting up by 5), `4A6`, `4A2`, `499`, `4A0`, `024`.
- `620` carries `02 59 B0` = 154,032 in bytes 2–4; unknown meaning (could be a trip or other counter).
- Many frames use a first byte as a message index (`610`: `20`, `611`: `21`, `613`: `28`, …), so treat `6xx` as a family of multiplexed status frames.

## 8. Scheduled snapshots (`obdx -snapshot`, added 2026-11-09)

Purpose: build up a history for the other app. Each run takes about 17 s: scan, connect, read, disconnect. It appends one JSON line to `~/.local/share/obdx/snapshots.jsonl` (host; override with `-file`) only when a rule matches, or always with `-force`. With `-quiet`, no adapter in range means a silent exit, so cron can run it every 10 minutes whether or not the car is nearby.

Rules (a row is written if any matches; checked in this order):
1. **warm-sample:** the engine is warm (rpm > 0, coolant ≥ `-minc` (a Celsius value, default 70 = 158 F), run time ≥ `-minrun` s, default 300), fewer than `-maxwarm` (default 4) warm rows exist for today, and the newest warm row is at least `-warmgap` minutes old (default 60). These are the coolant-trend samples. Up to 4 a day spread across the day gives samples in different load bands; the other app should pick the right band per day (compare at similar `load_pct`, `speed_kmh`, `ambient_c`). Older rows use `reason` `daily-warm` for the same thing. The 158 F (70 C) and 300 s defaults are guesses; tune them after the first real data.
2. **weekly:** the odometer was read and the newest row is 7+ days old.
3. **dtc-change:** the stored trouble codes differ from the newest row's.
4. **forced:** `-force`, which always writes.

Row fields (JSON; a missing field means the value was not read): `time`, `reason`, `odometer_mi` (broadcast ID 611), `coolant_c` (`0105` from `7E8`), `coolant_hybrid_c` (`0105` from `7EA`), `rpm`, `run_time_s` (`011F`), `speed_kmh`, `ambient_c` (`0146`, from `7EA`), `load_pct`, `voltage_v` (`0142`), `dtc_stored` (mode 03), `dtc_pending` (mode 07), `engine_warm`.

Status:
- Parsing and the rules are unit-tested (`snapshot_test.go`). First real rows, 2026-11-08 and 2026-11-09, decode sensibly [verified]:
  - Odometer 261,428 (2026-11-08 19:14), 261,542 (2026-11-09 11:38), 261,558 (12:40). That is about 100 mi/day, as the user drives. +16 mi in the hour before the 12:40 row.
  - Daily-warm row, 2026-11-09 12:40: coolant 190 F (88 C) on both ECUs, 2,607 rpm, 101 km/h, load 89%, run time 1,080 s, ambient 64 F (18 C), 13.6 V, no codes. This was a highway-load sample, not idle.
  - Rows at 11:38 (READY, engine not running): rpm 0, coolant 145 F (63 C) and 142 F (61 C), 14.7 V, run time 120 and 161 s. Run time went up 41 s over 43 s of real time, so it counts seconds, **including with the engine stopped**. Treat `run_time_s` as time since READY, not since the engine started. The rpm > 0 check does the engine-running test.
  - `coolant_c` and `coolant_hybrid_c` were identical in every row, so the hybrid ECU appears to mirror the engine value.
  - No codes seen yet, so the decoding of an actual trouble code is still untested on this car.
- **Comparability warning for trends:** coolant temperature depends on load and ambient temperature. A highway sample (89% load) and an idle sample are not directly comparable. The other app should compare coolant at similar `load_pct`, `speed_kmh` and `ambient_c`, or use steady cruising samples only.
- DTC decoding (letter, digits) is standard SAE J1979, but only the "no codes" reply has been seen on this car. Multi-frame code lists are stored raw as `multiframe:<line>`.
- Cron: `install-cron.sh` (host) installs or removes the entry (`--dry-run`, `--remove`, `--every`, `--dir`, `--file`). It runs every 10 minutes by default, wrapped in `flock -n` so a manual run and cron never fight for the single BLE connection. It replaces only its own marked line.

### Cold-start rows (`obdx -startup`, added 2026-11-10)

File `~/.local/share/obdx/startups.jsonl`. A manual run just before starting the car logs one `startup-point` row every 10 s (fields: `session`, `time`, `t_s` seconds since the engine ECU first answered, `coolant_c`, `coolant_hybrid_c`, `rpm`, `run_time_s`, `speed_kmh`, `load_pct`, `ambient_c`, `voltage_v`; the first point also has `odometer_mi`), then one `startup-summary` row (`start_coolant_c`, `cold_start` = starting coolant within 14 F (8 C) of ambient, `secs_to_70c`, `secs_to_80c`, `points`). Not yet run on the car. Compare `secs_to_70c` between cold starts at similar ambient temperature; the 14 F (8 C) cold-start test and the 158/176 F (70/80 C) marks are guesses to tune.

## 9. Hybrid-system and inverter temperatures: investigation (started 2026-11-11)

Goal: find out which of inverter coolant, MG1/MG2 inverter, upper/lower converter and inverter coolant pump temperatures can be read over OBD on this car with this adapter, and where. Read-only (services 01, 03, 07, 0A, 21). **Status: nothing is verified yet.** No address is built into coolmon and `inverter-pids.json` is unchanged.

### Verified negatives (what the forum posts claimed, and what this car does)

| Claim (PriusChat snippets, no pages opened) | This car | Source |
|---|---|---|
| Gen 2 inverter temperatures are in `21C3` on 7E2 | `7E2` `21C3` returns `7F 21 12` (service 21 exists, this ID does not) [verified] | `probe2.log`, 7E2 sweep |
| A Gen 3 pump value is `21D7` on 7E0 | `7E0` `21D7` returns `7F 21 12` [verified]; 7E2 `21D7` also `7F 21 12` [verified] | `probe2.log` |
| Service 22 | rejected on every ECU found [verified] | `sweep22.log` |
| Mode 01 on the hybrid ECU | 7EA supports 01 04 05 0B 0C 0D 0F 11 1C 1F, 21 30 31 33, 41 42 46 49 4A 4D 4E 5B, 65: no inverter temperatures [verified] | section 3 |

### New: `21C3` does answer, from the engine ECU (7E0), not the hybrid ECU

`7E0` `21C3` returns 25 bytes: `82 5D 75 61 00 00 FF 00 FF 00 FF 8A 58 8C 55 8D 5F 86 62 00 FF 00 FF 00 FF` [verified that it answers; meaning unknown, nothing decoded] (`probe2.log` line 1256, one capture, ignition ON, engine off). `coolmon -discover` does not read it (see "Problems with `-discover`" below). 7E0 answered 57 service-21 blocks in total (`probe2.log`); they have not been examined for temperatures yet.

### The 7E2 service-21 blocks (59 answered IDs, everything else `7F 21 12`)

Capture A is the 7E2 sweep in `probe2.log` (2026-11-07 16:37, ignition ON, engine off). Capture B is the `712` sweep in `sweep3.log` (2026-11-07 22:17). `712` (reply `71A`) returns the same blocks as `7E2` (reply `7EA`), including the same ASCII ID in `21C1`, and 39 of the 59 blocks are byte-identical between A and B (12 of them all zero), so I treat `712` as an alias of the hybrid ECU [unverified: why it answers on two request IDs is not known]. The car's state at A and B (how long since driving, ambient temperature) is **not recorded**; I have asked the user.

| Block | Bytes | State | First bytes (capture A, 2026-11-07 16:37) |
|---|---|---|---|
| `2100` | 4 | identical in A and B | `84 00 00 01` |
| `2101` | 25 | changed A to B | `00 65 4A 37 65 53 00 00 00 06 30 2C 29 51 80 19 …` |
| `2106` | 18 | identical in A and B | `00 04 00 00 01 00 00 00 04 00 00 00 00 00 00 00 …` |
| `2120` | 4 | identical in A and B | `8C 00 7C 07` |
| `2121` | 5 | identical in A and B | `00 00 81 00 00` |
| `2125` | 1 | all 00 in both |  |
| `2126` | 1 | identical in A and B | `C2` |
| `2132` | 46 | all 00 in both |  |
| `2133` | 46 | all 00 in both |  |
| `2134` | 46 | all 00 in both |  |
| `2135` | 46 | all 00 in both |  |
| `2136` | 46 | all 00 in both |  |
| `213E` | 39 | changed A to B | `00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 …` |
| `213F` | 46 | changed A to B | `00 00 00 00 01 20 01 28 01 06 01 08 00 00 00 00 …` |
| `2140` | 4 | identical in A and B | `94 00 00 01` |
| `2141` | 11 | changed A to B | `81 80 4A 4A 38 00 00 89 10 00 00` |
| `2144` | 3 | identical in A and B | `60 00 60` |
| `2146` | 32 | changed A to B | `08 00 00 00 00 00 80 00 7F 82 56 00 00 80 00 80 …` |
| `2160` | 4 | identical in A and B | `C3 01 99 99` |
| `2161` | 5 | changed A to B | `4A 48 4A 80 00` |
| `2162` | 5 | changed A to B | `44 46 46 80 00` |
| `2167` | 5 | identical in A and B | `80 00 80 00 00` |
| `2168` | 5 | identical in A and B | `80 00 80 02 00` |
| `2170` | 4 | changed A to B | `42 43 51 00` |
| `2171` | 4 | changed A to B | `41 43 44 00` |
| `2174` | 11 | changed A to B | `42 41 44 4E 00 01 CB 01 CB 00 00` |
| `2175` | 4 | changed A to B | `20 0C B2 40` |
| `2178` | 2 | all 00 in both |  |
| `2179` | 4 | changed A to B | `2C 78 0A 00` |
| `217C` | 2 | identical in A and B | `4B 32` |
| `217D` | 3 | changed A to B | `00 00 04` |
| `2180` | 4 | identical in A and B | `82 44 49 21` |
| `2181` | 39 | changed A to B | `34 83 34 49 34 62 34 20 34 20 34 39 34 39 34 20 …` |
| `2187` | 11 | changed A to B | `47 A3 50 1C 54 4A 4F 8C 00 00 00` |
| `218A` | 2 | changed A to B | `80 F7` |
| `218E` | 2 | identical in A and B | `00 80` |
| `2192` | 18 | changed A to B | `33 F7 03 34 83 00 0E 00 00 00 00 00 00 00 00 00 …` |
| `2195` | 18 | identical in A and B | `19 19 19 18 19 18 18 18 17 17 18 18 19 19 00 00 …` |
| `2198` | 11 | changed A to B | `80 CC 4E AA 00 83 84 7A 00 00 00` |
| `219B` | 4 | identical in A and B | `00 00 00 FF` |
| `21A0` | 4 | identical in A and B | `E4 01 F8 01` |
| `21A1` | 60 | identical in A and B | `00 00 00 00 00 00 00 00 00 00 00 00 00 02 00 02 …` |
| `21A2` | 32 | identical in A and B | `00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 …` |
| `21A3` | 18 | all 00 in both |  |
| `21A6` | 11 | all 00 in both |  |
| `21B0` | 11 | identical in A and B | `10 00 10 08 00 00 00 00 00 00 00` |
| `21B1` | 60 | identical in A and B | `05 3B 9D 2C 5D EB 3D 2C 2D 9E 39 04 99 51 9F 29 …` |
| `21B2` | 60 | all 00 in both |  |
| `21B3` | 60 | identical in A and B | `00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 …` |
| `21B4` | 39 | all 00 in both |  |
| `21B5` | 39 | changed A to B | `53 CD 02 07 01 E3 02 05 01 E0 01 D7 01 DD 02 18 …` |
| `21C0` | 4 | identical in A and B | `C0 00 80 01` |
| `21C1` | 25 | identical in A and B | `5A 56 57 34 23 20 20 50 34 31 30 20 20 04 00 41 …` |
| `21C2` | 18 | identical in A and B | `34 37 33 34 33 00 22 05 04 00 00 00 01 00 00 00 …` |
| `21D1` | 11 | identical in A and B | `7E 01 FF FF C8 8C 00 00 00 00 00` |
| `21E0` | 4 | identical in A and B | `E0 00 00 00` |
| `21E1` | 11 | changed A to B | `00 00 60 BA 00 00 40 F0 00 00 00` |
| `21E2` | 5 | identical in A and B | `F2 F7 D9 F3 F0` |
| `21E3` | 1 | all 00 in both |  |

### Candidate temperature bytes [unverified, confidence low]

Between A and B (5.7 hours apart) these bytes **only fell**, by 5 to 15 counts, and none rose. If they are temperatures with a -40 offset, as the 0105 PID uses, they went from about 77-106 F (25-41 C) to about 61-86 F (16-30 C), i.e. cooling toward ambient. That fits, but it is one comparison with no reference, so it proves nothing about which component each is.

| Block | Bytes (index) | A raw | B raw | A as raw-40 | B as raw-40 |
|---|---|---|---|---|---|
| `2161` | [0] [1] [2] | 4A 48 4A | 44 39 44 | 93 90 93 F (34 32 34 C) | 82 63 82 F (28 17 28 C) |
| `2162` | [0] [1] [2] | 44 46 46 | 39 38 39 | 82 86 86 F (28 30 30 C) | 63 61 63 F (17 16 17 C) |
| `2170` | [0] [1] [2] | 42 43 51 | 3B 3A 46 | 79 81 106 F (26 27 41 C) | 66 64 86 F (19 18 30 C) |
| `2171` | [0] [1] [2] | 41 43 44 | 3B 3A 3C | 77 81 82 F (25 27 28 C) | 66 64 68 F (19 18 20 C) |
| `2174` | [0] [1] [2] [3] | 42 41 44 4E | 3B 3A 3A 44 | 79 77 82 100 F (26 25 28 38 C) | 66 64 64 82 F (19 18 18 28 C) |
| `2175` | [3] | 40 | 3A | 75 F (24 C) | 64 F (18 C) |
| `2101` | [2] [3] | 4A 37 | 44 32 | 93 59 F (34 15 C) | 82 50 F (28 10 C) |

Notes: `2101[2]` equals `2161[0]` and `2161[2]` in both captures and changes the same way, so it is probably the same signal. `2101[3]` (59 to 50 F, 15 to 10 C) could be ambient temperature (the hybrid ECU reports ambient in `0146`); compare with the weather. `2187` bytes [0] [2] [4] [6] also fell by 6-8 but their neighbours changed by tens of counts, so they may be pairs of something else.

Other observations, **not findings**: `2195` (14 bytes, 0x17-0x19) was identical in A and B, which would fit slow-changing pack temperatures; the `80 00` patterns in `2146`, `2167`, `2168` could be signed values centred on zero; `2146[8]` (7F to 6D) and `2146[20]` (82 to A2) changed a lot.

### Problems with `coolmon -discover` (reported, coolmon code not changed)

1. It reads only 7E2 blocks (plus `0105` from 7E0). It never reads 7E0's 57 blocks, including the `21C3` that answers there.
2. It logs no rpm, speed, load or ambient, only `0105`. Separating "follows coolant" from "follows load" therefore needs the car's state to be written in `-note`.

Both gaps are covered by the separate `obdx -hybridlog` below; coolmon itself is unchanged.
3. It sends `21D7` to 7E2; the forum says 7E0. Moot here, since both reject it.

### The logger for these experiments (`obdx -hybridlog`, added 2026-11-11)

A new read-only mode, separate from coolmon. Each round it reads 9 context PIDs from both ECUs at once (`0105 010C 010D 0104 0111 011F 0142 0146 010F` sent to 7DF), then 47 blocks from 7E2 and 48 from 7E0 (every block that answered in `probe2.log` and was not all zero in every capture), then coolant, rpm and speed again. About 100 requests per round, roughly 15 to 20 seconds. It sends only services 01 and 21; a test checks every request in the lists, and the code refuses anything else.

Output: `~/.local/share/obdx/hybridlog/hybrid-<time>.jsonl`, one line per reply, each with its own millisecond timestamp:
```json
{"time":"2026-11-12T08:01:02.431-05:00","session":"20261112-080058","round":1,"header":"7E2","request":"2161","from":"7EA","payload":"61 61 4A 48 4A 80 00"}
```
`payload` is the reassembled reply as hex, starting with the service byte (`61` for service 21, `41` for mode 01, `7F` for a rejection). The first row of a session has round 0 and the `note`. Nothing is decoded in the file, so any reader (coolmon, other apps, the analysis here) decodes it later. Whether the format becomes shared between apps is left for the planned design session.

Caution for the experiments: the adapter takes one BLE connection at a time, so another app (Dr. Prius, Car Scanner) cannot read at the same moment as the laptop. Read the other app before or after a run, and write the values and the time in the note.

### DTCs related to inverter cooling

`P0A93` is the one named in the brief (inverter cooling system performance). `snapshots.jsonl` rows from 2026-11-08 and 2026-11-09 show stored (mode 03) and pending (mode 07) empty [verified, 4 rows]. Permanent codes (mode 0A) have not been read by `obdx`; coolmon reads 03, 07 and 0A at session start and end (`cmd/coolmon/collector.go`) but has not been run on the car. I am not listing other inverter DTCs without a source.

### Cold-soak capture, 2026-11-12 08:44 (ignition ON, engine off, parked since 2026-11-11 23:30, outdoor 52 F (11 C))

Source: `obdx -hybridlog -rounds 6 -every 5`, file `hybrid-20261112-084448.jsonl` (on the laptop), 709 rows, plus `obdx -capabilities` at 08:48 (`capabilities.log`). All values below are raw bytes from those runs; temperatures assume the standard offset of 40 [the offset is verified for the standard PIDs; for the candidate blocks it is an assumption].

- Standard PIDs, both ECUs agree: coolant `35` = 55 F (13 C) [verified, PID 0105]; ambient `33` = 52 F (11 C) [verified, 0146 on 7E2, matches the outdoor figure]; intake air `38` = 61 F (16 C), `39` at round 6 [verified, 010F]; voltage 12.011 V from the ECU and 12.0 V from the adapter [verified, agree to 0.1 V]; run time 0 s; rpm 0.
- Candidate blocks on 7E2, cold soak (all stayed within 1 count in 6 rounds): `2161` = `36 36 36 80 00` (57 F (14 C) each; first byte once read `35`, so it is a live value; last two bytes flicker `7F FF` / `80 00` / `80 01`, a signed 16-bit value near zero); `2162` = `35 35 35 80 00` (55 F (13 C), equal to the engine coolant); `2170` and `2171` = `38 38 38 80` and `2174` = `38 38 38 38 ...` (61 F (16 C), did not follow the intake air tick to `39`). **This cannot tell the sensors apart: after a night's soak everything reads about the same.** The hot and soak runs decide; nothing here is verified as inverter or MG temperature.
- Block `2101` on 7E2 holds three bytes that match standard PIDs: `38` then `33` then `35` (intake, ambient, coolant), later `3C` (68 F (20 C)) at 08:48 [`2101` bytes look like copies of PIDs; not an inverter source].
- Block `21E1` (both ECUs) has a free-running counter that rises by about 60 per round (`0716 0753 078E 07CA 0806 0842` on 7E2): not a measurement; ignore it in correlations.
- `21C3` on 7E0 answers again with the same shape as before (25 bytes, four value pairs `8A 58 8C 55 8D 5C 86 62`); meaning still unknown.

### Adapter timing, 2026-11-12 08:48 (`obdx -capabilities`, ignition ON, 20 or 10 samples each)

| Command | Mean | Median | Max | Source |
|---|---|---|---|---|
| ATRV (adapter-local) | 30 ms | 30 | 32 | capabilities.log [verified] |
| ATSH header switch | 30 ms | 30 | 32 | same |
| engine-ECU request (7E0 0105) | 95 ms | 75 | 242 | same |
| hybrid-ECU request (7E2 0146) | 60 ms | 60 | 61 | same |
| hybrid block 2161 / 2101 | 49 / 60 ms | 45 / 60 | 62 / 64 | same |

A fast cycle of five 7E0 requests took 228 ms (46 ms each); the hybrid burst (2 switches and 9 requests) took 570 ms median, 585 max. The hybridlog run read about 104 requests per round in 6 s (about 16 per second). The earlier 6.1 requests per second came from sweeps with many unanswered requests, which are slower [hypothesis]. Sustained rates over hours are not measured. Passive listening for 2 s in IG-ON saw 23 frames from 17 IDs.

### Wake experiment, 2026-11-12 09:09 to 09:51 (`obdx -buswatch`, passive; laptop in the car, no requests sent)

Source: the printed log of the run started 09:09:07 (file in `~/.local/share/obdx/experiments/`). Windows are about 1.5 s; `frames` is capped by the adapter buffer when traffic is heavy, so it is not a rate.

| Time | What | Bus | Adapter voltage |
|---|---|---|---|
| before 09:09:44 | car off, doors shut | silent | 12.7 V |
| 09:09:44 to 09:09:56 | user leaving the car (events not recorded) | active, 22 to 23 IDs, 12 s | 12.3 to 12.6 V |
| 09:10:05 to 09:10:17 | same (second burst) | active, 12 s | 12.5 to 12.6 V |
| **09:10:17 to 09:45:45** | **nobody near the car** | **silent, 35 min 29 s, zero frames** | **12.6 to 12.7 V, steady** |
| 09:45:46 to 09:45:55 | user approaching (unlabelled) | first window 13 frames from 1 ID, then 22 to 23 IDs, 9 s | 12.6 V |
| 09:46:07 to 09:46:10 | same | active, 3 s | 12.6 V |
| 09:46:47 to 09:47:36 | first, unmarked pass: wake, IG-ON, READY, off | active, 49 s | 12.0 V in IG-ON (dip to 11.6 V), **14.2 V from 09:47:12 to 09:47:16 (READY)**, then 12.3 to 12.4 V |
| 09:47:36 to 09:48:52 | idle after turn-off | silent, 1 min 17 s | 12.4 V |
| 09:48:52 to 09:49:50 | second, marked pass: START pressed 09:48:45, 09:49:00, 09:49:10, `done` at 09:49:32 | active, 58 s; 39 IDs in one window at 09:49:04 | 12.3 V, 11.8 to 12.1 V (IG-ON), **14.2 to 14.9 V from 09:49:14 (READY)**, 12.9 V when turned off at about 09:49:31 |
| from 09:49:50 | after turn-off | silent (watched to 09:51:55) | 12.6 V falling slowly to 12.4 V, then 12.5 V |

What this shows:
- **The bus is silent when the car is asleep and wakes at once**: the first window after a trigger already carried traffic [verified, four wakes]. A passive wait (`ATMA`) can replace polling.
- **Short wakes happen without a drive**: bursts of 3 to 12 s, 22 IDs, voltage never below 12.3 V, in the first two minutes after leaving and at the approach. They are not a drive. The first window of the 09:45:46 wake carried a single ID, then the rest joined [one observation].
- **After the car is turned off, the bus keeps talking for about 16 to 20 s, then is silent** (READY off at 09:47:16, silent 09:47:36; off at about 09:49:31, silent 09:49:50) [verified, two cases].
- **Adapter voltage identifies the state without sending anything** [verified in these two passes; thresholds are a guess]: asleep or resting 12.4 to 12.7 V; IG-ON about 12.0 V; READY (DC-DC running) 14.2 to 14.9 V; it recovers slowly after turn-off.
- **User's account of the events** (given afterwards, from memory): at 09:09 pressed Enter and left the car, locked it by pressing a finger against the door handle; a few minutes later walked near the car with the fob without touching or unlocking it; did not go near it again until after the 30 minutes. So the bursts at 09:09:44 and 09:10:05 are consistent with leaving and locking [unverified which event is which]. **Walking near the car with the fob, without touching it, produced no bus activity** if that walk fell in the 35-minute silent stretch, as the user says it did (exact time not noted). The approach at 09:45:46 is then the first contact after the timer [the user did not say whether it was a touch or just the fob].
- **Not answered**: whether the ECUs answer requests during a 12 s wake with no one in the car (nothing was sent). The unmarked first pass is dated by the bus (09:45:46 to 09:47:36), not by the user's recollection of "within a minute before 09:48:45", which does not match; the START marks at 09:48:45, 09:49:00 and 09:49:10 are the second pass (ACC, IG-ON, READY by the voltage).
- Cosmetic: while the bus is busy the windows shorten to about 0.4 s (the adapter's buffer fills), so cycles run faster than every 1.5 s.

### Hot capture and app readings, 2026-11-12 11:37 (ignition ON, engine off, just after a drive, outdoor 61 F (16 C))

Source: `obdx-logs/hybrid-20261112-113701.jsonl` (720 rows, 6 rounds, 11:37:01 to 11:38:20), with 11 `reference` rows from two apps read about 3 to 4 minutes later (Dr. Prius at 11:37:41 [default time, not typed], Car Scanner at 11:41). The original file is kept as `.orig`; the Car Scanner rows were first saved under a wrong app name and date (the user typed a reading at the app-name prompt, and the time check treated 11:41 as yesterday: both fixed in the file and in the program).

Standard PIDs [verified]: engine coolant `76` then `75` = 172 F (78 C) falling to 171 F (77 C) [both ECUs agree]; ambient `38` = 61 F (16 C) (matches the outdoor figure); intake air `46` then `47` = 86 F (30 C), 88 F (31 C); rpm 0; voltage 12.3 V. **App check:** Car Scanner showed coolant 163 F (73 C) at 11:41, 3.5 minutes after the car's 171 F (77 C): a cooling rate of about 1 C per minute, plausible.

Apps at 11:41 (Car Scanner): MG1 inverter 90 F (32 C); MG2 inverter 86 F (30 C); inverter coolant `30` entered **in F by mistake or as 30 C: unit to be confirmed** (as F it would be -1 C, impossible); boost converter 91 F (33 C); battery TB1 to TB3 74 F, 78 F, 73 F (23.3, 25.4, 23.0 C). Dr. Prius (11:37): BATT TEMP1 to 3 73 F, 77 F, 73 F (22.7, 24.8, 22.6 C). The two apps agree on the battery temperatures within 1 F.

Candidate blocks on 7E2, cold (08:44) against hot (11:37), offset 40 assumed [unverified for these blocks]:

| Block | Cold | Hot | Change | Nearest app value |
|---|---|---|---|---|
| `2170` (3 values) | 61 F (16 C) each | 86, 82, 86 to 88 F (30, 28, 30 to 31 C) | +12 to +15 C | MG1 inverter 32 C, MG2 inverter 30 C |
| `2171` (3 values) | 61 F (16 C) each | 82, 81, 84 F (28, 27, 29 C) | +11 to +13 C | same group |
| `2174` (4 values) | 61 F (16 C) each | 86, 88, 82, 88 F (30, 31, 28, 31 C) | +12 to +15 C | same group; four app values: MG1, MG2, boost, coolant |
| `2161` (3 values) | 57 F (14 C) each | 117 F (47 C) each | +33 C | none: hotter than any app value |
| `2162` (3 values) | 55 F (13 C) each | 111, 113, 113 F (44, 45, 45 C) | +31 to +32 C | none |
| `2175` last byte | `36` | `43`, `44` | +13 to +14 raw | unknown |
| `2187` four 16-bit values | `3F0F 431E 4617 4340` | `44DE 48F0 4B0C 48D1` | +1300 to +1500 raw | unknown scale |

- `2101` bytes 4 to 7 are copies of standard PIDs: `46`/`47` (intake, ticks with 010F in the same round), `38` (ambient), `76`/`75` (coolant) [verified by the matching ticks]. Not an inverter source.
- `2195` holds 14 bytes of 21 to 23 (decimal, no offset) unchanged from cold to hot: the same neighbourhood as the app battery temperatures (22.6 to 25.4 C) but the app's middle sensor reads about 2 C above any byte, so it is not a clean match [unverified].
- **Reading so far:** `2170`, `2171` and `2174` rise by about 12 to 15 C from a cold soak and land at 27 to 31 C, close to the apps' MG1, MG2, boost converter and inverter coolant values (30 to 33 C, read 3 to 4 minutes later, when the stopped inverter may still have been warming). `2161` and `2162` rise by over 30 C to 44 to 47 C: possibly motor or transaxle temperatures, which neither app list included. **Nothing is verified: the three-block group cannot be told apart, the app values are one reading each, and the timing differs by minutes.** The soak run (the same blocks as they cool for 30 minutes) and a second app reading with more fields should separate them.

### Hybrid blocks through a cold start, 2026-11-13 07:08 to 07:37 (recorder, every 30 s; car in READY, mostly idling, parked)

Source: `archive/db-2026-11/obdx-2026-11.db` (`raw` table, channels `hv_2161` and so on; see "The November 2026 database" below). Offset 40 assumed for these bytes [unverified]; values in C. Coolant for reference: 14 C at 07:08, 50 C at 07:12, 78 C at 07:16, 87 C from 07:20.

| Block, byte | 07:08 | 07:12 | 07:16 | 07:20 | 07:28 | 07:36 | Behaviour |
|---|---|---|---|---|---|---|---|
| `2161` bytes 0 and 2 (always equal) | 14 | 17 | 25 | 34 | 52 | 59 | rises steadily and keeps rising after the coolant has levelled at 87 C: a slow thermal mass |
| `2161` byte 1 | 14 | 14 | 14 | 14 | 14 | 14 | constant at the cold value |
| `2162` bytes 0 and 2 (equal) | 14 | 15 | 23 | 30 | 48 | 61 | same shape as `2161`, starting about 3 minutes later |
| `2170` byte 2 | 16 | 29 | 33 | 38 | 42 | 46 | rises with the coolant at first, then slowly |
| `2170` byte 0 | 16 | 16 | 21 | 28 | 18 | 36 | rises and falls by 10 C or more within minutes |
| `2171` byte 2 | 16 | 22 | 31 | 31 | 31 | 38 | steps up |
| `2171` byte 0 | 16 | 20 | 20 | 17 | 28 | 25 | fluctuates |
| `2174` byte 3 | 16 | 40 | 47 | 49 | 57 | 57 | rises in steps to 57 C |
| `2174` bytes 0 and 1 | 16 | 16 | 17 / 27 | 21 / 22 | 43 / 24 | 26 / 31 | start flat, then fluctuate |
| `2175` last byte | 13 | 12 | 13 | 13 | 16 | 21 | slow rise after 07:20 (a counter or a temperature) |

- Compared with the hot capture on 11-12 after a drive (OBD-NOTES above): `2170`, `2171` and `2174` read 27 to 31 C there and the apps showed 30 to 33 C for the MG1 and MG2 inverters, the boost converter and the inverter coolant. Here, idling for half an hour, the same bytes range 16 to 57 C. `2161` and `2162` read 44 to 47 C after the drive and 59 to 61 C here, while no app value was near them.
- **Reading so far, nothing verified:** the bytes that fluctuate by 10 C or more within minutes (`2170` and `2171` byte 0, `2174` bytes 0 and 1) behave like a fluid temperature that moves as the cooling pump or engine cycles, which fits "inverter coolant"; the steady risers `2161` and `2162` (two equal values plus a constant) behave like large thermal masses, perhaps motor or transaxle temperatures, which neither app listed. To pair a byte with an app value the readings must be taken at nearly the same time: record, then stop the recorder, then read the app within a minute and compare with the stored row nearest in time.

### Warm start after a 3 h 50 min soak, 2026-11-14 13:52 (recorder; reported by the user)

- **History (user's account):** drove 07:00 to 10:00, about 70 miles, turned the car off at 10:00, turned it on again "seconds before" starting the recorder at 13:52:36. The engine's run-time counter (PID 011F) read 142 s (2 min 22 s) at the first stored reading (13:52:47), so it had been running about 2.4 minutes; the car was started roughly 13:50:25. The soak was therefore about 3 h 50 min, not the 2 h first assumed.
- **First readings [verified, from the database]:** coolant 113 F (45 C) at 13:52:46, engine at about 1,280 rpm (fast idle), ambient 52 F (11 C), intake air 64 F (18 C), hybrid-ECU coolant 113 F (45 C), adapter 14.7 V. On the clean cold start of 11-13 (ambient 46 F (8 C)) the coolant was 57 F (14 C) at the start, 79 F (26 C) after 2 min and 122 F (50 C) after 4 min; here it reached 113 F (45 C) in 2.4 min.
- **Reading:** the engine kept noticeable heat for almost 4 hours (about 34 C above ambient after 2.4 minutes of running, so it started well above ambient). One possibility is the Prius coolant heat storage tank; that is a guess and has not been checked for the Prius v [unverified]. Treat this run as a warm start, not a cold-soak. It is useful as the second point on the soak-time curve. The only clean cold start remains 2026-11-13 07:08.
- After 14:00 the coolant swung between 97 F (36 C) and 113 F (45 C) while the engine cycled on and off in READY.
- **First borrowed-adapter run (control socket):** `-hybridlog -rounds 3` ran through the recorder at 13:53:33 to 13:53:52 (`paused` and `resumed` markers named `hybridlog`; a 19.5 s gap in the coolant series). Data: `obdx-logs/hybrid-20261114-135333.jsonl`, 355 rows, warm engine.

### A short drive and a clean turn-off, 2026-11-14 14:11 to 14:25 (recorder, with marks)

All times EST. (`obdx -dbstatus` run in the container shows UTC, five hours ahead.)

- **Sessions:** 13:52:46 to 14:10:56 parked at idle (the warm start above); the recorder was stopped and restarted at 14:10:56; 14:11:08 to 14:19:05 a drive; 14:24:51 to 14:25:17 a new start, then the recorder was stopped.
- **The drive [verified, from the database]:** 7 min 57 s, speed up to 61 km/h (38 mph), about 3.2 km (2.0 miles) by integrating the speed readings, rpm up to 3,252, coolant 100 F (38 C) rising to 160 F (71 C) at the peak and 142 F (61 C) at the end, 99% coverage (472 speed readings in 477 s). The odometer was read once, 30 s in (262,691 miles); it is not read at the end of a session.
- **First sighting of the 30 s silence rule on the real car:** the user pressed `5` (off) at 14:19:05, the same second as the last stored reading. The recorder wrote `session-end: engine ECU silent` at 14:19:36 (31 s later), with the session ended at 14:19:05. This time the adapter link did **not** drop at turn-off (no `adapter-lost`), unlike 11-13 07:55. The bus then showed a 7 s burst at 14:19:37 and went silent at 14:19:44. One sample each; whether the link drop depends on something (such as how the car was switched off) is not known.
- **While the car sat:** bus bursts of 7 s (14:23:59) and 3 s (14:24:17) with the user away; the recorder sent nothing during them, as designed (short bursts are not probed).
- **Ignore:** the `off` mark at 14:24:54 was pressed by mistake just before the start (user's instruction); the real off mark is 14:19:05. Marks cannot be edited in the database, so this line is the correction.
- **One decode error:** at 14:09:37 an rpm reply came back 3 bytes long where 4 are needed (raw `41 0C 00`), probably cut short in transit. The raw row is stored; 1 of 4,688 rpm readings.

### First paired readings: Car Scanner against the stored hybrid blocks, 2026-11-14 17:19 (strong match, one condition)

Source: `obdx-logs/app-readings-20261114.txt` (Car Scanner, phone clock 17:20, minute only) against the recorder's rows at 17:18:54 to 17:18:55; the recorder was stopped at 17:19:00. Offset-40 reading assumed (stored byte minus 40 = degC). The app gave F; C in parentheses. Dr. Prius was not read.

| Car Scanner (17:20) | Stored byte (17:18:55) | Reading | Match |
|---|---|---|---|
| Ambient 48.2 F (9 C) | ambient PID 9 C | | exact (checks the clocks agree) |
| MG1 inverter 80.6 F (27 C) | `2170` byte 0 = 0x43 | 27 C | exact |
| MG2 inverter 80.6 F (27 C) | `2171` byte 0 = 0x43 | 27 C | exact (but `2170` byte 0 also 27 C, so the pairing of the two is by the block, not by value) |
| Boost converter 78.8 F (26 C) | `2174` byte 1 = 0x42 | 26 C | exact |
| Boost converter 149 F (65 C) | `2174` byte 3 = 0x69 | 65 C | exact; 65 is a distinctive value, so this is the strongest match; it looks like a held maximum |
| Inverter MG2 temp max 122 F (50 C) | `2170` byte 2 and `2171` byte 2 = 0x5A | 50 C | exact, in both blocks (a max for each inverter?) |
| Boost converter 82.4 F (28 C) | `2171` byte 1 = 0x44 | 28 C | fits, but could be other bytes near 28 C |
| Inverter MG2 after IG-ON 82.4 F (28 C) | not found | | the stored block holds no separate "at IG-ON" value; the 82.4 line may be the same reading as above |
| Inverter coolant 26 (no unit) | `2174` byte 1 = 26 C, if the unit is C | | as F it would be -3 C, impossible; so 26 C, same value as the boost converter, so not separable here |
| Engine coolant 165.2 F (74 C) | PID coolant 80 C at 17:18:59 | | 6 C lower a minute later: the engine was off and cooling, time known only to the minute |

- **Reading [first condition only]:** blocks `2170`, `2171` and `2174` hold the inverter and boost-converter temperatures (current values in the first bytes, maxima in later bytes), with the offset-40 conversion. This is the first reading where several distinct values (27, 26, 65 and 50 C) all fit at once, so a coincidence is unlikely, but the notes' rule stands: a byte is verified only after a second, different condition also fits (another reading at a different temperature). Not verified yet. Not yet in `inverter-pids.json`.
- **Not matched:** `2161` and `2162` read 73 to 75 C (first bytes) and 64 to 74 C; the app lines for MG1 motor, MG2 motor and ATF were blank (not shown by the app?), so they remain candidates for those.
- **Reading the stored rows:** the `2170` and `2171` raw payloads come out of SQLite as text (`apCEZ` plus a trailing NUL) instead of bytes; the bytes are `61 70 43 45 5A 00` and `61 71 43 44 5A 00`. Decode them as bytes, not text, when the decoder for these blocks is written.

### The 30 minute drive, 2026-11-14 16:44 to 17:19 (recorder, marks)

- **Drive [verified, database]:** 16:44:13 to about 17:18, up to 103 km/h (64 mph), coolant 171 F (77 C) at the start (a warm start, about 4.5 hours after the previous drive) then 185 to 190 F (85 to 88 C); odometer 262,729 miles at 16:45 and 262,748 at 17:14.
- **Suspend during the drive:** the laptop went to sleep at 17:11:09 and the recorder saw `resume: no tick for 2m13s` at 17:13:22, with a new session at 17:13:24, 2 s after the wake. 134 s of the drive were not recorded. The cause is unknown (lid closed, or automatic suspend).
- **Marks:** `ig-on` twice (16:44:14 and :17, the second a repeat), `ready` at 16:44:23. No `off` mark; the recorder was stopped at 17:19:00.

### Second and third paired readings, 2026-11-16 (Car Scanner against the stored blocks; times EST, the user's file gives UTC)

Source: `obdx-logs/app-readings-20261116.txt`. Offset-40 reading (stored byte minus 40 = degC). The app gave F; C in parentheses.

**Reading A, cold (IG-ON, app at 07:26:29; stored rows every 30 s at 07:23:21 to 07:24:51, recorder stopped 07:25:16).** Ambient 36 F (2 C), engine coolant 37 F (3 C), inverter coolant 3 (unit not given; 3 C), MG1, MG2 and boost converter 61 F (16 C), both inverter maxima 61 F (16 C), aux battery 2, HV intake air 40 F (4 C).

| Block | Stored bytes | Reading |
|---|---|---|
| `2170` | `38 38 38 80` | 16, 16, 16 C: matches MG1 inverter 16 C and its max 16 C |
| `2171` | `38 38 38 80` | 16, 16, 16 C: matches MG2 inverter 16 C and its max 16 C |
| `2174` | `38 38 38 38 80 00 00 00 00` | 16, 16, 16, 16 C: matches the boost converter 16 C |
| `2175` last byte | `2b` | **3 C: matches the inverter coolant 3** |
| `2161`, `2162` | `2b 2b 2b` | 3, 3, 3 C (same as coolant and ambient, so no information) |

**Reading B, after the drive (READY; recorder stopped 08:40:05, app read at 08:40:23, the user's corrected times; the last stored rows are 08:38:10 to 08:39:39, so the newest is 44 s before the app reading).** Ambient 43 F (6 C), engine coolant 160 F (71 C), inverter coolant 19, MG1 and MG2 70 F (21 C), boost converter 68 F (20 C), MG1 max 109 F (43 C), MG2 max 88 F (31 C).

| Block | Stored bytes at 08:39:39 (earlier rows in the same minute differ by 1 to 3 C) | Reading |
|---|---|---|
| `2170` | `3e 3f 53` | 22, 23, 43 C: byte 2 = **43 C = MG1 max, exact** |
| `2171` | `3c 3d 47` | 20, 21, 31 C: byte 2 = **31 C = MG2 max, exact** |
| `2174` | `40 40 3f 59 ...` | 24, 24, 23, 49 C: the boost converter 20 C sits in the first bytes (19 to 20 C at 08:38:10); byte 3 = 49 C is a held maximum (65 C on 11-14) |
| `2175` last byte | `3b` | **19 C = the inverter coolant 19, exact** |
| `2161` | `5b 5b 5c` | 51, 51, 52 C: no app value near it |
| `2162` | `55 56 59` | 45, 46, 49 C: no app value near it |

- **Reading [matched under three conditions: 11-14 hot (27, 26, 65, 50 C), 11-16 cold (16 C all, coolant 3), 11-16 after a drive (43, 31 maxima, coolant 19)]:**
  - `2170` = MG1 inverter: **byte 2 = maximum seen** (43 C against the app's 43 C; 16 C cold). Byte 0 is the current temperature: 27 C on 11-14 (app 27), 16 C cold (app 16), 22 C against the app's 21 C at B (off by 1, with the stored row 44 s older and rising about 1 C every 30 s). Byte 1 fits worse (29 C on 11-14).
  - `2171` = MG2 inverter: **byte 2 = maximum seen** (31 C against 31 C; 16 C cold). Byte 0 is the current temperature (27 C on 11-14 against 27; 16 cold; 20 C at B against 21), within 1 C each time; byte 1 was 28 C on 11-14 (app 27) and 21 C at B (app 21).
  - `2175` **last byte = inverter coolant temperature**: 3 C cold (app 3), 19 C at B (app 19); on 11-14 25 C against the app's 26.
- **Not settled:** `2174` (boost converter). Cold it read 16 C, the app's 16 C, and on 11-14 byte 3 was 65 C, the app's boost line 149 F (65 C). At B the app's boost converter was 68 F (20 C) but `2174` bytes 0 to 2 read 24, 24, 23 C at 08:39:39 (they had been 19, 18, 23 at 08:38:10 and rose 4 C in the last 30 s), and byte 3 was 49 C with no app maximum to compare. The block holds boost-converter temperatures, but which byte is the app's number is not settled, so `2174` stays raw. `2161` and `2162` are still unmatched (the app lines for motor and transaxle were blank); at 51 to 52 C and 45 to 49 C after the drive, with the engine coolant at 71 C and the inverters at 20 C, they are likely motor and transaxle-fluid temperatures [unverified].
- **Decoded in the recorder since 2026-11-16** as the derived channels `mg1_inv`, `mg1_inv_max`, `mg2_inv`, `mg2_inv_max` and `inv_coolant` (byte minus 40, C); the boost converter and `2161`/`2162` stay raw. Not yet in `inverter-pids.json` (coolmon's own table) or used by coolmon.

### A phone app holding the adapter, 2026-11-16

After reading A the user restarted the recorder (07:30:51) while Car Scanner was still connected. The recorder could not connect (the adapter takes one connection) and sat in its search back-off until the user restarted it at 08:12:30. **The first half of the drive, 07:31 to 08:12, was not recorded**; reading B comes from the second half. Fix built the same day: the recorder screen's `w` key looks for the adapter now; `Wake`, a mark and a borrowed turn also end a long back-off sleep immediately (before, a wake during a 15-minute back-off only took effect when the sleep ended). The remedy for the cause is to close the app first.

### The November 2026 database (`archive/db-2026-11/obdx-2026-11.db`; the Prius v, 2026-11-12 to 2026-11-16)

This is the recorder's database from the first week, kept as the evidence behind the findings above. It used to sit in `obdx-logs/db` (the recorder was run with `--dbdir obdx-logs/db`); it was moved on 2026-12-06 because `devdata/` is gitignored and disposable and `obdx-logs/` is for experiment logs. It is **not** the live data: the service records into `~/.local/share/obdx/db`. Treat the archive as read-only. **The file is not in git** (`tools/obdx/archive/` is gitignored, and it was removed from the history before the big merge into `main`): the readings show when the car was driven and parked, so it stays off GitHub. It exists only on the machine that holds this folder, so keep a copy elsewhere. A fresh clone has the findings and the table below, not the raw data.

- **Contents:** 16 sessions, 121 markers, about 8,600 samples each of coolant, rpm, load, throttle and speed, and 297 each of the slow channels (hybrid coolant, ambient, intake air, voltage, run time, the inverter channels) and of the raw hybrid blocks `hv_2101`, `hv_2161`, `hv_2162`, `hv_2170`, `hv_2171` (46,776 raw rows in all, so the inverter decoding can be redone with `-redecode` on a copy). It also has 12 odometer reads and 16 trouble-code reads of each kind. It has no `summaries` table: it was recorded before 2026-11-17.
- **Summaries** were recomputed, not stored (`obdx -summaries 16`, which reads only the current month's file, so run it on a copy named for the current month; the archive itself is never opened for writing). Times are EST (UTC-5; the program prints local time). Temperatures in F because the table is tight: 57 F is 14 C, 189 F is 87 C, 192 F is 89 C, 135 F is 57 C.

| start (EST) | min | coolant at start | coolant max | inverter max | engine starts | what it was |
|---|---|---|---|---|---|---|
| 11-12 21:34 | 16 | 158 F | 190 F | 135 F | 22 | |
| 11-12 21:51 | 5 | 189 F | 190 F | 135 F | 6 | |
| 11-13 07:08 | 29 | 57 F | 192 F | 115 F | 16 | the clean cold start |
| 11-13 07:38 | 17 | 176 F | 176 F | 115 F | 0 | |
| 11-14 13:52 | 18 | 113 F | 117 F | 91 F | 3 | warm start after the 3 h 50 min soak; joined mid-drive |
| 11-14 14:11 | 7 | 104 F | 160 F | 100 F | 12 | the short drive and clean turn-off |
| 11-14 14:24 | 0 | 135 F | 136 F | 72 F | 1 | |
| 11-14 16:44 | 26 | 171 F | 192 F | 117 F | 27 | the 30 minute drive |
| 11-14 17:13 | 5 | 181 F | 190 F | 122 F | 10 | |
| 11-16 07:23 | 2 | 37 F | 37 F | 61 F | 0 | |
| 11-16 08:12 | 15 | 176 F | 189 F | 100 F | 30 | joined mid-drive; the recorder missed 07:31 to 08:12 (adapter held by a phone app) |
| 11-16 08:31 | 6 | 172 F | 187 F | 109 F | 3 | |
| 11-16 08:38 | 1 | 172 F | 172 F | 109 F | 2 | |
| 11-16 08:55 | 0 | 151 F | 151 F | 109 F | 0 | |
| 11-16 09:07 | 7 | 180 F | 189 F | 109 F | 19 | |
| 11-16 09:15 | 0 | 174 F | 174 F | 109 F | 0 | |

- **Not stated by the table:** miles are blank for every session (only 12 odometer reads exist), no session had a stored trouble code, and the "what it was" column is my matching of start times to the entries above, not something the database says. The two "joined mid-drive" sessions count engine starts from after the join, so they undercount.

### Next experiments (need the user; read-only; car parked safely)

Run `coolmon -discover` in three states and compare which bytes track `0105` and which do not: cold parked (ignition ON, engine off, after hours of sitting), right after a 15 to 20 minute drive (hot), and again after 30 minutes of sitting. A byte is verified only after two different conditions both fit a reference. Candidates are not verified until the user reads the same value on another app or screen, or takes a measurement.

## 10. Cold-start protocol (draft, 2026-11-16)

How the head-gasket watch defines a cold start, with the first real cases from the recorder data, is in [COLDSTART.md](COLDSTART.md). All thresholds there are provisional.

## 11. Other cars: vehicle profiles (started 2026-12-01)

obdx picks a car with a *vehicle profile* (`profile/`, `obdx -record -vehicle <id>`; default `prius-v`, which is
everything above, unchanged). A profile is the adapter start-up commands, the ignition and running voltage
guesses, and a default sampling plan. A car other than the Prius records into its own database folder
(`<data folder>/db-<id>`) unless `-dbdir` is given.

### 11.1 2012 Mazda MX-5 Miata (NC) Grand Touring, `mazda-nc`
First capture 2026-12-01 (`miata-probe-1.log`, ignition on, engine off; `miata-listen-1.log`, engine running, parked; dash odometer 26,855 mi).
- **Protocol [verified]:** ISO 15765-4 CAN 11-bit/500 kbaud, so `ATSP6` is right. Only the engine ECU answers (7E0 -> 7E8). Nothing answered on 7C0, 7C2, 7C4, 7D0, 7B0, 7E2, 7E4 or 7A0, and the service 21 sweep on 7C0 found nothing: no hybrid ECU, as expected.
- **VIN [verified]:** `JM1NC2PF4C0221379` (0902), which is an NC Miata, model year 2012.
- **Supported PIDs [verified, decoded from the bitmaps]:**
  - 0100: 01 03 04 05 06 07 0B 0C 0D 0E 0F 10 11 13 15 1C 1F 20
  - 0120: 21 2C 2E 2F 30 31 33 34 3C 40
  - 0140: 41 42 43 44 45 46 47 49 4A 4C
  - 0160 and beyond: not supported (`7F 01 12`), so **no `01A6`**: the standard odometer PID does not exist on this car.
- **The plan's 14 PIDs are all in the supported lists [verified that they are advertised]:** coolant 05, rpm 0C, speed 0D, load 04, throttle 11, ambient 46, voltage 42, intake air 0F, run time 1F, MAP 0B, trims 06 and 07, timing 0E, MAF 10. A live recorder run still has to show the values are sensible.
- **Supported but not in the plan:** fuel level 2F, distance since codes cleared 31, distance with MIL on 21, warm-ups since clear 30, barometric 33, wide-band O2 34, catalyst temperature 3C, absolute load 43, commanded equivalence ratio 44, relative throttle 45, absolute throttle B 47, pedal D and E 49 and 4A, commanded throttle 4C. Candidates to add later.
- **Modes 21 and 22 on 7E0:** 21xx gives `7F 21 31` (out of range). 2201 gives `7F 22 12` (sub-function not supported), and 22F190 and 22F186 give `7F 22 31` (out of range). The ECU knows service 22, so Mazda mode 22 PIDs may exist, but the Toyota-style requests found nothing. The recorder does not allow service 22 yet.
- **Odometer: NOT FOUND (2026-12-02, `miata-canmap-1.log`).** The unfiltered `-listen` hit `BUFFER FULL` after 20 frames, so `-canmap` (6 s per ID, engine running, parked, dash 26,855 mi) found 22 active broadcast IDs: 081 085 090 200 201 204 211 212 215 21A 231 240 274 39A 420 430 472 4B0 4EC 4F0 4F1 4FF. I searched every distinct frame the log prints (the log shows at most 10 distinct payloads per ID) for the odometer as miles, km, tenths and hundredths, 2 to 4 bytes, big- and little-endian, +-3, plus BCD and ASCII digits: **no hit**. An odometer changes rarely, so a broadcast one would show as one steady payload; the steady IDs are 204, 231, 274, 39A, 472, 4B0, 4F0, 4F1 and 212, and none holds it. So it is not broadcast on this bus at 1 frame per 6 s or faster, or not while parked, or it is encoded in some other way. Other guesses from the frames [unverified]: 4B0 `27 10` x4 looks like four wheel speeds at zero (0x2710 = 10000 offset), 200 and 201 and 211 and 21A and 4EC carry counters or live values. Remaining options: a drive capture (slow or moving-only IDs), `-scan` for other modules (cluster) that answer a physical request, Mazda mode 22 on 7E0. Until then the odometer is left out of the plan (blank).
- **First drive with the phone logger (2026-12-02, Pixel 10 + VeePeak BLE, the phone's `db-mazda-nc` database) [verified from the database].**
  - The first run used the Prius plan by mistake (the phone had no vehicle choice yet): 40 min, coolant, rpm, speed, load, throttle, volts, intake air and the three trouble-code channels answered; ambient (7E2), the hybrid blocks and the odometer did not, as expected on a gas car.
  - The second run used the `mazda-nc` plan (session 3, 8 min, 99% speed coverage): coolant 79 to 98 C (174 to 208 F), rpm 697 to 4,631, speed up to 121 km/h (75 mph), ECU volts 13.3 to 13.8 V, and the plan's extra channels all answered, one reading each 30 s: `ambient_ecu` 11 C (52 F), MAP 17 to 69, MAF 2.0 to 29.9, timing 5.5 to 50, short trim -4.7 to +10.2 %, long trim -3.1 to +14.1 %. Trouble codes 0/0/0. **So all 14 plan PIDs return live values**, and the plan is confirmed.
  - **Odometer cross-check [verified, one short drive]:** dash 26,855 mi on 2026-12-01, 26,866 mi at about 16:24 UTC on 2026-12-02 (user, read when parked at the end of the first drive; the time is the user's recollection, not a logged value), and 26,871 mi after session 3. Session 3's speed integrated over time (km/h x seconds between readings, gaps over 5 s skipped) is 4.85 mi against +5 on the dash (whole miles), so the speed channel is in km/h and the odometer reference holds. The recorder still stores no Miata odometer: the source is not found (above).
  - Voltage while running (13.3 to 13.8 V) is the alternator charging, so a `VoltsHigh` of 13.5 sits inside that range: treat the ignition/running voltage guesses as still unsettled for a gas car (the adapter read 9.7 V at the start of the first session, probably a dip while cranking, and 13.6 V at the start of the later ones).
- **Odometer: where else to look (web research, 2026-12-03) [unverified: nothing here was tried on the car].**
  - **Hypothesis: the cluster is on MS-CAN, not the bus we read.** Ford and Mazda cars from about 2003-04 put the instrument cluster on a medium-speed CAN (MS-CAN, 125 kbaud, OBD pins 3 and 11), apart from the diagnostic HS-CAN on pins 6 and 14 that the VeePeak and every `-canmap` run read. A stock ELM327 cannot reach pins 3 and 11; FORScan uses an adapter with an HS/MS switch ([FORScan guide](https://forum.forscan.org/viewtopic.php?p=4), [adding a switch](https://blog.obdii365.com/2016/05/15/add-hs-ms-can-switch-to-elm327/)). If the NC's cluster is there, that would explain why none of the 22 HS-CAN IDs holds the odometer. Not confirmed for the NC: an RX-8 owner [reports](https://forum.forscan.org/viewtopic.php?p=15634) no MS-CAN wires on the port, and the NC's own pins are unchecked. **Open check (the user): are pins 3 and 11 populated on the Miata's OBD connector?**
  - **No documented odometer PID.** No standard PID (`01A6` is not supported), no Mazda mode 22 PID found (a [Mazda mode 22 example](https://www.dfrobot.com/forum/topic/1049) is for the engine ECU on 7E0 only, and our probes found no working mode 22 there). The only CAN odometer PID the search found was a [Nissan Leaf's](https://leaf-obd.readthedocs.io/en/latest/pid/5c5.html), which does not carry over.
  - **Mazda treats the odometer as tamper-resistant:** [bulletins](https://static.nhtsa.gov/odi/tsbs/2022/MC-10217209-0001.pdf) have a replacement cluster start at zero and a third-party service set its mileage; a 2007-2010 Mazda3 [bulletin](https://workshop-manuals.com/mazda/6/l4-2.5l/instrument_panel_gauges_and_warning_indicators/odometer/component_information/technical_service_bulletins/instruments_odometer_write_deletion_on_m-mds/) removed the write function from the dealer tool (that says nothing about reading).
  - **No community CAN database lists an NC odometer.** [RaceChrono's NC thread](https://racechrono.com/forum/discussion/comment/11320/) covers rpm, speed and pedal; an [index of CAN databases](https://www.github.com/iDoka/awesome-automotive-can-id) lists Mazda entries (SkyActiv, RX-8) that were not searched. FORScan's coverage of the NC cluster is [disputed](https://diag.net/discussion/soa3l0cb9d4rwf0yhu35akrrna) in the sources seen.
  - **Fallbacks that need no source (built 2026-12-03, not yet run on the Miata):** (1) PID `0131`, distance since codes cleared, which the Miata advertises (not the odometer: it resets when codes are cleared); (2) distance from the speed channel integrated over time, anchored to an odometer value the user types in now and then. The anchor check on 2026-12-02 gave 4.85 mi against +5 on the dash. In the code: channel `dist_cleared` (PID 0131, km, in the `mazda-nc` slow group, every 30 s); session summaries carry `miles_from_speed` (with `speed_covered_s`) and `dist_cleared_delta_km` for any car, next to the odometer's `miles` when there is one; the phone's "Type odometer" button saves the typed value as a marker `odometer typed: N mi` (the user's reading, not a recorded one).
- Voltages: 12.25 V / 13.5 V copied from the Prius, still a guess. The probe's ATRV was not logged, so no reading yet.
- Gas-car handling (2026-12-03): ambient in summaries, the cold-start check and the recorder screen falls back to `ambient_ecu` when there is no hybrid-ECU `ambient`. `engine_starts` (rpm 0 to above 0 inside a session) is **correct for the Miata**, which has no stop-start and no hybrid restarts: a stall and restart count as two. I had called it a hybrid-only metric; for the Miata it is not. It would be wrong only for a stop-start car (the Encore, unverified), which needs its own rule after a capture.

### 11.3 2012 Toyota Prius v (bought 2026-12-03, not yet connected)
A second Prius v, a model year earlier than the one verified in sections 1 to 10. Since 2026-12-11 it has no dialect of its own (there was
`prius-v-2012`, derived from `prius-v`): it is a `prius-v` vehicle with its own folder by VIN, shown as "not verified" because the checks were made on
a 2013 (`Verification.Years`). If a first connection shows it reads differently, it gets a dialect then, with only the difference. The layers below
are the older description (family, year, car); year and car are now both the vehicle's. Three layers of data, each kept where it belongs:
- **All Prius v (the family):** the start-up, the plan, how replies decode, the hybrid-block meanings. Written once, in `prius-v`.
- **One model year (2012 against 2013):** what has been verified for that year and anything found to differ. Nothing yet: the
  year is assumed to match. A difference is recorded here and, if it changes behaviour, as a field of that year's profile.
- **This one car:** its recordings, its VIN (read at the first connection, not yet known), its odometer anchor and its baselines
  (cold-start and temperature history), which are never shared with another car or another year.
**To verify on the first connection (all [unverified] until then):** (1) the VIN (`0902`), which also confirms the year; (2) that
the engine ECU (7E0) and the hybrid ECU (7E2) both answer and that the plan's 14 PIDs and the seven hybrid blocks reply;
(3) the odometer frame (CAN ID 611, bytes 5 to 7) against the dash; (4) the ready-state voltage (the 13.5 V threshold) and the
inverter temperatures against Car Scanner; (5) the supported-PID bitmaps (`-probe`), compared with the 2013's.

### 11.2 2018 Buick Encore Essence (1.4 L turbo), `buick-encore`
First capture 2026-12-13 (`buick-probe-2.log`, engine running, parked; dash odometer 64,958 mi). `buick-probe-1.log` (same night, a few minutes earlier) is **unusable**: the adapter's replies ran one command behind from the first `ATE0` on and every car request got `STOPPED` (296 of them), ending in `WRITE FAILED`; no car reply at all. Probable cause: another client or a bad adapter state [not shown]; the rerun, with the phone's Bluetooth off and the adapter replugged, was clean.
- **Ignition on, engine off [verified]:** `buick-probe-3.log` (22:48 EST, note "ignition on, engine off", the same night, after the engine-running probe): the same replies, same PID lists, same VIN; only the order in which 7E8, 7EA and 7EB answer the first request differs. So the supported lists do not depend on the engine running.
- **Protocol [verified]:** ISO 15765-4 CAN 11-bit/500 kbaud (`ATSP6`).
- **VIN [verified]:** `KL4CJGSB3JB688738` (0902): a 2018 Encore (10th character J). The dialect matches `KL4CJGSB` (and the make's `KL4`, a guess).
- **ECUs answering 0100 [verified]:** the engine ECU on 7E0/7E8 and two small ones on 7EA and 7EB (the ECUs at request addresses 7E2 and 7E3, going by the standard request + 8 reply numbering), probably the transmission and another module [guess]. 7EA supports only PIDs 01 and 42 (module voltage); 7EB 01, 0A and 42. The recorder reads from 7E0 only. Nothing answered on 7C0, 7C2, 7C4, 7D0, 7B0, 7E4 or 7A0.
- **Supported PIDs, engine ECU 7E8 [verified, decoded from the bitmaps]:**
  - 0100: 01 03 04 05 06 07 0A 0B 0C 0D 0E 0F 10 11 13 14 15 1C 1F 20
  - 0120: 21 2E 2F 30 31 32 33 3C 40
  - 0140: 41 42 43 44 45 46 47 49 4A 4C 4F 51 60
  - 0160: 68 only; `0180` NO DATA, so **no `01A6`**: no standard odometer PID.
- **Plan [verified that the PIDs are advertised]:** all 15 channels of the gas plan are in the lists above, including `maf` (PID 10, unlike the Elantra), `map`, `0131` and ambient `0146`. That they return sensible values is not yet checked on a drive. **No boost PID:** `0170` is not supported, so the manifold pressure (`map`, 0B) is what there is; whether it reads above 100 kPa under boost is for a drive to show. Supported but not in the plan: fuel pressure 0A, O2 sensors 13 and 14 (via 15), distance with MIL 21, fuel level 2F, warm-ups 30, barometric 33, catalyst temperature 3C, absolute load 43, equivalence ratio 44, relative throttle 45, absolute throttle B 47, pedals 49 and 4A, commanded throttle 4C, fuel type 51, intake air temperature sensor 68.
- **Services 21 and 22 on 7E0 and on 7E2 [verified]:** service 21 is refused (`7F 21 11`, not supported). Service 22 exists but the requests tried found nothing: `2201` gives `7F 22 12` (sub-function not supported) and `22F190`, `22F186` give `7F 22 31` (out of range). The recorder does not allow service 22 yet. TesterPresent `3E00` gets `7F 3E 12` from both ECUs.
- **Odometer: not found yet.** The unfiltered `-listen` (`buick-listen-1.log`, engine running, parked, dash 64,958 mi) overflowed after 19 frames from 18 IDs (0AA 0BE 0C1 0C5 0C7 0C9 0D1 0F1 0F9 18E 191 1C6 1E5 1E7 1EB 1F3 1F5 451): none holds 64,958 mi, 104,540 km or tenths or hundredths of either within +-3 in 2 to 4 bytes either way round. A wider search (within 2 %) found only 0xFFFF and 0x10000 sentinels, not an odometer. This bus is far busier than the Miata's or the Elantra's: 0A0 and 0B0 groups had about 100 frames in 1.2 s, and the canmap's buffer overflowed in group 0C0. The first canmap run stopped early (550 bytes); it was rerun under the same name and **`buick-canmap-1.log` is now complete** (2026-12-14, 13 min, the phone's Bluetooth off, the phone itself switched off partway): 95 active IDs, 349 payloads shown (at most 10 distinct per ID), searched as above plus BCD and ASCII digits: **no hit**. The active IDs: 0AA 0BE 0C1 0C5 0C7 0C9 0D1 0F1 0F9 12A 130 135 137 139 140 148 160 17D 182 185 189 18E 191 19D 1A1 1A3 1A6 1AA 1AF 1BA 1C3 1C4 1C5 1C6 1C7 1CF 1DF 1E1 1E5 1E7 1E9 1EB 1ED 1F1 1F3 1F4 1F5 1FC 210 214 232 233 234 287 2C3 2D3 2F1 2F9 32A 331 348 34A 34C 362 3C1 3C9 3D1 3D3 3E9 3ED 3F1 3F9 3FB 3FC 451 4C1 4C5 4C9 4D1 4D9 4E1 4E9 4F1 500 514 52A 530 589 770 772 773 778 77A 77F 780. The car broadcasts its VIN as ASCII (4E1 holds the last 8 characters, 514 characters 2 to 9), which is not the odometer. Same as the Miata and the Elantra: not found parked. The OBDb Buick-Encore signalset (section 11.5) lists no odometer either. Next: the same canmap after a drive of known length, then compare which steady payload moved by about that distance. No standard PID and no service 21. Next, as for the Miata and the Elantra: `-listen` and `-canmap` with the engine running, parked, then a drive capture. The unrecorded options are service 22 (needs the recorder to allow it, and a PID to ask for) and another module.
- It may have stop-start, which makes rpm go to 0 and back inside a session [unverified]; `engine_starts` would then count each restart.
- Voltages: 12.25 V / 13.5 V copied from the Prius, still a guess.

### 11.4 2014 Hyundai Elantra (MD), `hyundai-elantra`
First capture 2026-12-06 (`elantra-probe-1.log` ignition on, engine off; `elantra-listen-1.log` engine running, parked; `elantra-canmap-1.log` engine running, parked; dash odometer 56,399 mi for all three). The phone had recorded this car on the generic profile before.
- **Protocol [verified]:** ISO 15765-4 CAN 11-bit/500 kbaud (`ATSP6`).
- **VIN [verified]:** `5NPDH4AE8EH545238` (0902): a 2014 Elantra (10th character E), built in the US. The profile matches on the first 8 characters, `5NPDH4AE`; a different engine or body of Elantra would need its own check.
- **ECUs that answer 0100 [verified]:** the engine ECU on 7E0/7E8 and a second ECU on 7E9 (the transmission, going by the address [guess]). 7E9 supports only PIDs 01, 30 and 31, so the recorder reads everything from 7E0 (the 7E2 header gets nothing: no hybrid ECU). Nothing answered on 7C0, 7C2, 7C4, 7D0, 7B0, 7E2, 7E4 or 7A0.
- **Supported PIDs, engine ECU [verified, decoded from the bitmaps]:**
  - 0100: 01 03 04 05 06 07 0B 0C 0D 0E 0F 11 13 15 1C 1F 20
  - 0120: 21 2E 2F 30 31 32 33 34 3C 3E 40
  - 0140: 41 42 43 44 45 46 47 49 4A 4C 4D 4E 55 56
  - 0160 and beyond: NO DATA, so **no `01A6`**: no standard odometer PID.
- **Plan:** the gas plan minus `maf`: this car has **no PID 10** (mass air flow); it does advertise MAP (0B). Every other plan PID is in the lists above, including `0131` (`dist_cleared`) and ambient (`0146`) on the engine ECU. That they answer with sensible values is not yet checked on a drive.
- **Mode 21 on 7E0 [verified that it answers, meaning unknown]:** 2101 and 2102 return 40-byte replies (`61 01 ...`, `61 02 ...`) and 2103 an 11-byte one. They are manufacturer data and nothing is decoded (the Prius `hv_*` blocks were raw only until verified; the same rule here). Service 22 is refused (`7F 22 11`, not supported). Service 21 is already allowed in the recorder, so these blocks could be added as raw channels when we want to look for oil, transmission or odometer data in them.
- **TesterPresent (3E00)** got a reply (`7E 00`) on 7E0: the probe, run with no recorder alive, sends it straight to the adapter (the recorder's control socket refuses it, which is what the Miata run showed). It changes nothing in the car; noted because the notes elsewhere say only read services are sent.
- **Odometer: not found (2026-12-06, `elantra-canmap-1.log`, complete: all 128 groups).** The unfiltered `-listen` overflowed after 17 frames, so `-canmap` (6 s per ID, engine running, parked, dash 56,399 mi) found 31 active broadcast IDs: 0A0 0A1 153 164 165 18F 1F1 220 260 2A0 2B0 2C0 316 329 350 370 382 430 43F 440 4B1 4F0 4F1 545 59B 5A0 5A2 5E4 5F0 5FA 690. I searched every payload the log prints (at most 10 distinct per ID; 175 in all) for the odometer as miles, km, tenths and hundredths, 2 to 4 bytes either way round, +-3, plus BCD and ASCII digits: **no hit**. The steady IDs (1F1, 2C0, 370, 4B1, 4F1, 5A0, 5A2, 5E4, 5F0, 5FA, 690) hold none either, and neither do the mode 21 blocks 2101 to 2103. Same result as the Miata: not on this bus at 1 frame per 6 s or faster while parked, or in another encoding. The first capture's canmap (`elantra-canmap-1.log`, 1,682 bytes, stopped at group 250) was overwritten by this run. Options left: a drive capture (moving-only IDs), `-scan` for other modules that answer a direct request, the mode 21 blocks over a drive.
- **A lead from OBDb (2026-12-14, not tested):** its Hyundai-Elantra signalset has the odometer on the **instrument cluster, request address 7C6 (reply 7CE), service 22, identifier B002**: kilometres at bit offset 48 (24 bits) and miles at bit offset 72 (24 bits). If the offsets count from the first data byte after `62 B0 02` (my reading of how its Prius entry is laid out [unverified]), the miles are bytes 9 to 11 of the data, which would read `00 DC 4F` for 56,399. Our probes never addressed 7C6 (headers tried: 7C0 7C2 7C4 7D0 7B0 7E0 7E2 7E4 7A0; `-scan` sends only `0100` and `2100`). Caution: that signalset has particulate-filter signals, which suggests a newer generation than this 2014 car, so it may not apply. Test: `ATSH7C6` then `22B002` (the interactive mode, section 11.5).
- Voltages: 12.25 V / 13.5 V copied from the Prius, still a guess.
- **OBDb odometer lead tested [verified, 2026-12-16, `elantra-svc22-1.log`, dash 56915]:** the cluster at request address 7C6 **answers** (from 7CE), so the module exists. But `22B002` and `22F190` both give `7F 22 22` (conditions not correct): the module is there and refuses these requests in its present state, which was **ignition on, engine off** [verified]. `elantra-svc22-2.log` (**engine running, parked**, `3E00` first): the cluster answers TesterPresent (`7CE 02 7E 00`) but `22B002` and `22F190` still give `7F 22 22`. `elantra-svc22-3.log` (engine running, parked; the user did not notice any change on the dash, but was watching the laptop): `1003` (extended session) was **accepted** (`7CE 02 50 03`) but `22B002` and `22F190` still give `7F 22 22`. So neither the engine state, TesterPresent nor the extended session unlocks service 22 on this cluster. Not tried: the car moving; security access (service 27, deliberately not attempted). Search closed unless a drive test is wanted.

### 11.5 Where others have written vehicles down (searched 2026-12-14)
- **OBDb** (<https://github.com/OBDb>): community documentation of OBD parameters per make and model, one repository per model (about 800 when listed through GitHub's API on 2026-12-14), each with `signalsets/v3/default.json`: for each signal the request address and reply address, the service and identifier (`{"22": "B002"}`), the bit offset and length, the scaling and the unit. The generic layer is its `SAEJ1979` repository. Repositories exist for **Mazda-MX-5**, **Hyundai-Elantra**, **Buick-Encore** and **Toyota-Prius-v** (and the Encore GX, Envision, LaCrosse). Licence CC BY-SA 4.0, and its notice asks anyone shipping a product with OBDb data to get in touch first: reading it for our own notes is fine, copying its tables into the app is not decided (attribution, share-alike, and that notice).
  - **Toyota-Prius-v:** the odometer is `22 0103` on the combination meter at request address **700** (also 701 and 747 for other versions): a unit byte (1 = km, 2 = miles) then a 24-bit count. Our Prius notes say service 22 gave nothing on the ECUs we asked, and the odometer came from CAN 611; 700 was not among them. Not tested.
  - **Hyundai-Elantra:** the odometer at 7C6, identifier B002 (section 11.4). Its "odometer event" signals at 7A0 are tyre-sensor events, not the car's odometer.
  - **Mazda-3** (looked up 2026-12-15, `signalsets/v3/default.json`, 260 commands, mostly 7E0 service 22): **odometer leads, all on 7E0** (our car's engine ECU, which answers `22F190`): `22 F817` total distance, lifetime (32 bits at bit 32, km divided by 10; no year limit), `22 DD01` odometer (24 bits, km; listed for 2014 on), `22 F4A6` vehicle odometer (32 bits, km divided by 10; listed for 2019 on), and `22 F431` / `22 F421` distance since DTC clear / with MIL (16 bits, km). Also oil-change distance (`22 0519`, 2014 to 2016) and distance to empty (`22 4194`). Tested on our 2011: see section 11.6, only `22F431` answers. The expected reading is about 307,390 km (191007 mi), so 3,073,900 in tenths of a km.
  - **Mazda-MX-5:** modules 720 and 726 (tyre data), 7E0 (60 engine signals, all service 22) and 7E1 (transmission). **No odometer** (agrees with section 11.1).
  - **Buick-Encore:** 241 (tyre data), 7E0 and 7E2: service 22 identifiers such as `000D` vehicle speed, `002F` fuel remaining, `1940` transmission fluid temperature. **No odometer.** It does show the engine ECU's service 22 takes two-byte identifiers like these, unlike the `2201` we sent.
- **Other places the searches turned up (not opened, so not checked):** commaai's `opendbc` (DBC files, signal layouts for broadcast CAN frames, by platform); CSS Electronics' OBD2 data pack (DBC files and PID tables); `iDoka/awesome-automotive-can-id` (an index of CAN databases by maker); AutoPi's community PID library; the OBDChat vehicle-database wiki; Wikipedia's OBD-II PIDs page.
- **Interactive mode for one-off requests** (no flags; it saves nothing by itself, so keep the output with `tee`): `:init`, then `ATSH7C6`, then `22B002`. `:quit` leaves.

### 11.6 2011 Mazda 3 (BL), `mazda-3`
- **Capture:** `mazda3-probe-2.log` (2026-12-15, engine running, dash odometer 191007). `mazda3-probe-1.log` is unusable: every reply STOPPED (replies out of step with the commands, as in `buick-probe-1.log`); after the adapter was replugged the second probe was clean.
- **Protocol [verified]:** ISO 15765-4 CAN 11-bit/500 kbaud (`ATSP6`), so the shared start-up works.
- **VIN [verified]:** `JM1BL1VF9B1427824` (0902, and `22F190` on 7E0 gives the same). The 10th character `B` is model year 2011. Prefix `JM1BL1VF` is in the dialect; `JM1BL` is a guess for the family.
- **ECUs answering 0100 [verified]:** the engine ECU on 7E0/7E8 and a second ECU on 7E9 (probably the transmission [guess]). 7E9 supports a short list (01 04 05 0C 0D 0E 0F 11 1C 1F 20, 21 30 31 40, 41 42 49). Nothing answered on 7C0, 7C2, 7C4, 7D0, 7B0, 7E2, 7E4 or 7A0.
- **Supported PIDs, engine ECU 7E8 [verified, decoded from the bitmaps]:**
  - 0100: 01 03 04 05 06 07 0B 0C 0D 0E 0F 10 11 13 15 1C 1F 20
  - 0120: 21 2C 2E 2F 30 31 32 33 34 3C 40
  - 0140: 41 42 43 44 45 46 47 49 4A 4C 60
  - 0160: 67 only; `0180` NO DATA, so **no `01A6`**: no standard odometer PID.
- **Plan [verified]:** all 15 gas-plan PIDs are in the 7E8 lists (coolant 05, rpm 0C, speed 0D, load 04, throttle 11, ambient 46, voltage 42, intake 0F, run time 1F, MAP 0B, fuel trims 06/07, timing 0E, MAF 10, distance since cleared 31), so the dialect uses the gas plan unchanged. Values on a drive are not checked.
- **Services on 7E0 [verified]:** service 21 refused (`7F 21 11`); `2201` gives `7F 22 13`; `22F190` works (VIN, see above); `22F186` gives `7F 22 31`. TesterPresent `3E00` answers.
- **Listen and canmap [verified, 2026-12-15, engine running, parked, dash 191007]:** `mazda3-listen-1.log` saw 17 IDs in 20 s (BUFFER FULL). `mazda3-canmap-1.log` is complete (20 s per ID) with **40 active IDs**: 082 090 0FD 131 150 160 165 170 190 200 201 205 20F 211 212 219 228 22E 231 240 250 275 340 350 37B 39E 400 405 420 428 430 433 436 454 461 4B0 4EC 4F0 4F1 501.
- **Delta test [verified, 2026-12-15]:** after a short drive, `mazda3-canmap-2.log` (dash 191015, so +8 mi, about +12.9 km; same 40 IDs) was compared with `mazda3-canmap-1.log` (191007). No field in any ID matches the new reading in any unit or scale (the value search of the first run, repeated), and no steady field (at most 4 distinct payloads) rose by about 8 mi, 13 km, or the same in tenths or hundredths. The odometer is **not broadcast on this bus while parked**.
- **Drive capture [verified, 2026-12-16]:** `mazda3-canmap-3.log`, a canmap run while driving (dash 191023 at the start, 191030 at the end, so the odometer rose during the run). The same 40 IDs were active, so driving adds no new broadcast IDs. No payload holds any value from 191022 to 191031 mi, or the km equivalent, in any unit, scale or bit width (same search as above). **The odometer is not on the diagnostic bus, parked or driving.** Mazda 3 odometer search closed: fallbacks only.
- **OBDb leads tested [verified, 2026-12-15, `mazda3-svc22-1.log`, engine running, dash 191007]:** `22F817`, `22DD01` and `22F4A6` on 7E0 all give `7F 22 31` (out of range): **not supported on this 2011**. `22F431` answers `62 F4 31 2C BF`: 0x2CBF = 11,455 km (7,118 mi) since codes were cleared, the same figure as standard PID `0131`; it is not the odometer. So the odometer is not available over service 22 on 7E0.
- **Odometer: not found.** Searched every payload for 191007 mi and its km (about 307,390) as miles, km, tenths and hundredths (2-4 bytes, both byte orders, small tolerance), as any bit-width 12 to 32 at any bit offset with scales 1/256 to 16 (within 1.5 mi), and as BCD and ASCII. No matches. Same outcome as the Miata (same maker, section 11.1), so the odometer is probably on another bus (MS-CAN, pins 3 and 11) or not broadcast while parked. Not tried: a drive capture; a second parked run after the odometer has risen (a delta test, as on the Buick, section 11.2); OBDb's Mazda 3 repository, if there is one (not looked up).

## Change log
- 2026-12-16: Elantra (2014): extended session `1003` accepted by the cluster at 7C6, but service 22 reads (`22B002`, `22F190`) still refused with `7F 22 22`; odometer not read (section 11.4).
- 2026-12-16: Elantra (2014): the cluster at 7C6 still refuses `22B002` and `22F190` (`7F 22 22`) with the engine running and after TesterPresent; extended session and a drive not tried (section 11.4).
- 2026-12-16: Elantra (2014): the cluster at 7C6 answers (from 7CE) but refuses `22B002` and `22F190` with `7F 22 22` (conditions not correct); odometer not read yet (section 11.4).
- 2026-12-16: Mazda 3 (2011) drive capture (191023 to 191030): same 40 IDs, no odometer; search closed, fallbacks only (section 11.6).
- 2026-12-15: Mazda 3 (2011) delta canmap after a drive (191007 to 191015): no odometer field on the diagnostic bus (section 11.6).
- 2026-12-15: terminal bell when a person has to act: a guided question or step waiting for Enter, a one-shot run finished (`log written to`), or an error stopped the run. Only on a terminal; `-nobell` or `OBDX_NOBELL=1` turns it off (`bell.go`).
- 2026-12-15: the one-shot tools (`-probe`, `-listen`, `-canmap`, `-sweep`, `-odo`, `-scan`, `-hybridlog`, `-check`) now check right after connecting that the adapter answers in step (`ATI`, `ATRV`, `ATI`; one retry). If not, they stop at once and say to turn the phone Bluetooth off, close other apps, and unplug and replug the adapter (`adaptercheck.go`). Prompted by `buick-probe-1.log` and `mazda3-probe-1.log`, which were whole runs of STOPPED.
- 2026-12-15: Mazda 3 (2011): OBDb's odometer DIDs `22F817`, `22DD01`, `22F4A6` are refused on 7E0 (`7F 22 31`); only `22F431` (distance since cleared, 11,455 km) answers. Odometer still not found (section 11.6).
- 2026-12-15: Mazda 3 (2011) listen and canmap complete (40 IDs), odometer not found in any payload (section 11.6).
- 2026-12-15: 2011 Mazda 3 (BL) first clean capture (`mazda3-probe-2.log`) and `mazda-3` dialect: CAN 11/500, VIN JM1BL1VF9B1427824, engine ECU 7E0 plus a second on 7E9, all 15 plan PIDs advertised, no 01A6; odometer not searched yet (section 11.6).
- 2026-12-14: Buick canmap complete (95 IDs, no odometer); `-canmap` now prints progress and time left; OBDb (section 11.5) found: it has repos for all four cars and gives a service 22 odometer for the Elantra (7C6, B002, untested) and the Prius v (700, 0103, untested).
- 2026-12-14: Buick Encore (2018) first clean capture (`buick-probe-2.log`): CAN 11/500, VIN KL4CJGSB3JB688738, engine ECU 7E0 plus two small ECUs, all 15 plan PIDs advertised including MAF, no 01A6, no boost PID, service 22 exists but unprobed; `buick-probe-1.log` unusable (section 11.2). The dialect is partly verified for 2018.
- 2026-12-07: Elantra (2014) first capture and `hyundai-elantra` profile: CAN 11/500, VIN 5NPDH4AE8EH545238, engine ECU 7E0 plus a second ECU on 7E9, no MAF, no 01A6; canmap complete (31 IDs), odometer not found (section 11.4).
- 2026-12-03: section 11.3, `prius-v-2012` profile (a used 2012 Prius v being bought), derived from the 2013's; layers: family, year, car.
- 2026-12-03: gas cars: ambient falls back to `ambient_ecu` (summary, cold-start check, recorder screen); `engine_starts` confirmed right for the Miata (section 11.1).
- 2026-12-03: Miata (NC) odometer: web research added to section 11.1 (MS-CAN hypothesis, no documented PID, fallbacks planned); nothing tried on the car.
- 2026-12-02: Miata (NC) first drive on the phone logger: all 14 plan PIDs return live values, speed matches the dash odometer (4.85 mi against +5), odometer source still not found (section 11.1).
- 2026-12-02: Miata (NC) canmap: 22 broadcast IDs, odometer not in any of them (section 11.1).
- 2026-12-02: Miata (NC) first capture: CAN 11/500, engine ECU only, VIN JM1NC2PF4C0221379, all 14 plan PIDs advertised, no 01A6, odometer not found in a 20-frame listen (section 11.1).
- 2026-12-01: section 11, vehicle profiles; Miata (NC) and Encore placeholders, nothing captured yet.
- 2026-11-17: development and real data are separate: `go run`/`go test` use `tools/obdx/devdata/` (gitignored), a `build.sh` build uses `~/.local/share/obdx`; `-dev`, `-prod`, `OBDX_DIR`. The recorder reports its database folder (`Status.DBDir`, the live screen, the dashboard), and `-dbstatus` prints the full path.
- 2026-11-17: `install-recorder.sh` (recorder as a systemd user service), a `service` trigger in the system log, and a recorder-service check in the dashboard's Setup tab. Cron and the wake service are left in place until the recorder produces their rows.
- 2026-11-16: `obdx-tui` Recorder tab (6): live recorder status over the socket plus sessions, markers and newest values from the database; `odometer-boost` markers; runs through the recorder say "via the recorder" in the system log.
- 2026-11-17: control-socket ops `odo-fast` and `odo-normal` (recorder reads the odometer every ms for ttl_s seconds on a client's request; each read costs a gap of about 5 s in the fast series). Details in README.md and DATA-STORE.md.
- 2026-11-16: decoder for the verified inverter bytes (derived channels `mg1_inv`, `mg1_inv_max`, `mg2_inv`, `mg2_inv_max`, `inv_coolant`; `obdx -redecode` fills in older data). On a copy of the real database it decoded all 280 stored readings of each block; values at 08:39:39 are 22, 43, 20, 31 and 19 C, as in the table above.
- 2026-11-16: inverter bytes matched under three conditions: `2170` (MG1) and `2171` (MG2) byte 0 current and byte 2 maximum; `2175` last byte inverter coolant; `2174` (boost converter) not settled. Recorder screen key `w` (look for the adapter now) and a sleep that wakes for it; a phone app holding the adapter cost the first half of a drive.
- 2026-11-14: first paired readings (Car Scanner against the stored blocks): `2170`, `2171`, `2174` match the MG1/MG2 inverter and boost converter temperatures, including a maximum of 65 C and 50 C. One condition only; not verified, `inverter-pids.json` unchanged. A 2 min suspend during the 30 min drive.
- 2026-11-14: first real sighting of the 30 s silence rule (session-end 31 s after the last reading, no link drop this time); a short drive recorded with 99% coverage. See section 9.
- 2026-11-14: control socket (`ctl/`) tried on the car: the recorder paused for a borrowed `-hybridlog` run and resumed (19 s). Warm-start data point recorded (section 9: coolant 113 F (45 C) 2.4 minutes after starting, 3 h 50 min after a 70-mile drive).
- 2026-11-11: data-store decisions recorded in `DATA-STORE.md`: raw stored for every channel (clear, reliable, then sparse; about 173 MB a month with decoded rows); coolmon will read the database (trial); exploration modes become requests to the recorder; scheduled jobs read the database. Corrected the decoded-row size to 18 bytes (whole-number values are stored as small integers by SQLite).
- 2026-11-11: data-store design (`DATA-STORE.md`): one recorder is the only process that talks to the adapter; everything else reads the database. Agreed sample rates in three user-configurable categories (`sampling` package, `obdx -showconfig`): fast 1 s (coolant, rpm, speed, load, throttle), slow 30 s (ambient, voltage, intake air, run time, hybrid coolant, 7 candidate hybrid-ECU blocks), session (odometer, trouble codes). Sizing with the car awake 4-12 h/day at random: about 200 MB a month with raw and decoded tables, 1.1 GB a year raw (`design/sizing.py`). Nothing recorded yet; recorder not built.
- 2026-11-11: obdx-tui shows signal strength: a dBm column in Events and, in Overview, the average dBm of runs that connected versus runs whose connects all failed. Prompted by a run of connect-failed events (`le-connection-abort-by-local`, `discover services: timeout`) at 11:00-11:29 while the user was away from the car; cause not yet known (weak signal or adapter busy are the hypotheses).
- 2026-11-11: temperatures shown to people now list the primary unit first with the other in parentheses (F first by default), and only the primary unit where space is tight. The primary unit is a setting in `~/.config/obdx/config.json` (`temp_unit`, default F). New `units` package; applied to coolmon and to obdx's console and run-log lines. Data files keep Celsius.
- 2026-11-11: added `obdx -hybridlog`, a read-only time-series logger (7E2 and 7E0 service-21 blocks plus rpm, speed, load, ambient, coolant from both ECUs) for the inverter-temperature experiments. Not yet run on the car. The user does not know the car's state or the weather at the two 2026-11-07 captures, so the candidate comparison stays a hint.
- 2026-11-11: started the hybrid-system / inverter temperature investigation (section 9). Verified: 21C3 and 21D7 are rejected on 7E2 and 21D7 on 7E0; 21C3 answers on 7E0 (25 bytes, meaning unknown). Unverified candidates: bytes in 2161, 2162, 2170, 2171, 2174, 2175 and 2101 that fell 5-15 counts between two captures 5.7 h apart. Nothing verified; inverter-pids.json unchanged.
- 2026-11-11: added `cmd/coolmon`, a cooling-system monitor TUI (engine coolant levels and trends, post-service test report, `-discover` for hybrid-ECU blocks). Inverter temperatures are NOT verified on this car: `21C3` (forum, Gen 2) got no reply from `7E2` in `probe2.log`. Only simulated so far; not yet run on the car. See `cmd/coolmon/README.md`.
- 2026-11-08: first version. Odometer not found; 12 request IDs swept with service 21.
- 2026-11-08: added the list of raw logs available for review.
- 2026-11-10: `obdx-tui` gained a Run tab to force any process (forced snapshot, snapshot as cron, cold-start manual, cold-start as wake, odometer) with live output and cancel; runs go through the shared flock.
- 2026-11-10: added the system log (`events.jsonl`: one line per obdx run, plus install/remove records from the installers; `-trigger`, `-events` flags) and `obdx-tui`, a dashboard about the tool itself (adoption, last run, counts, trends, setup checks). The `events` Go package holds the schema and the aggregation. This is about the tool's behaviour, not vehicle data.
- 2026-11-10: added `-runlog` (verbose run history for cold-start runs: RUN begin, scan result, connect tries, one RESULT line). The wake installer enables it by default; `--no-runlog` disables it.
- 2026-11-10: first wake-service run (2026-11-09 23:15) reached the adapter but the first connect aborted and service discovery then timed out, so the unit failed. `obdx` now retries the whole connect + discovery sequence 4 times, and scheduled (`-quiet` snapshot/startup) runs that still cannot connect log a stamped line and exit 0.
- 2026-11-10: `install-cron.sh` now also installs the wake service (`--no-wake` skips it, `--wait` sets the wait; `--remove` removes both).
- 2026-11-10: added `-coldonly` and `install-wake.sh` (run the cold-start tracker on laptop resume). `-startup` and `-snapshot` exit silently with `-quiet` when no adapter is in range. Installers now resolve relative `--dir` to absolute paths.
- 2026-11-10: added `-startup`, a manual cold-start tracker writing `startups.jsonl`. Not yet run on the car.
- 2026-11-09: warm samples are now up to 4 a day, at least 60 minutes apart (`-maxwarm`, `-warmgap`); reason renamed `daily-warm` to `warm-sample` (older rows keep the old name).
- 2026-11-09: added `install-cron.sh`.
- 2026-11-09: added `-snapshot` (cron-friendly logger with daily-warm / weekly / dtc-change / forced rules) and section 8. Not yet run on the car.
- 2026-11-08: **odometer found**: broadcast CAN ID 611, bytes 5–7 big-endian, miles (261,324, matches the dash). Added `-listen`, `-canmap`, `-odo` and the broadcast ID list (section 7).
- 2026-11-08: `obdx -odo` reproduced 261,324 mi (`odo1.log`); after a drive it read 261,326 mi (`odo2.log`, +2). Dash re-check after the drive pending.
- 2026-11-08: service 22 is unsupported on every ECU found (`sweep22.log`, added to the raw-log table). Odometer still not found. Next: passive CAN listening (`ATMA`).
