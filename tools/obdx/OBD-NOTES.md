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
- `0105` coolant temperature (°C = A − 40). Both ECUs report it.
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

## Change log
- 2026-11-08: first version. Odometer not found; 12 request IDs swept with service 21.
- 2026-11-08: added the list of raw logs available for review.
- 2026-11-08: **odometer found**: broadcast CAN ID 611, bytes 5–7 big-endian, miles (261,324, matches the dash). Added `-listen`, `-canmap`, `-odo` and the broadcast ID list (section 7).
- 2026-11-08: `obdx -odo` reproduced 261,324 mi (`odo1.log`); after a drive it read 261,326 mi (`odo2.log`, +2). Dash re-check after the drive pending.
- 2026-11-08: service 22 is unsupported on every ECU found (`sweep22.log`, added to the raw-log table). Odometer still not found. Next: passive CAN listening (`ATMA`).
