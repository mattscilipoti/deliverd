# framework-laptop

Checks and tuning for a Framework Laptop 12th Gen (i7-1260P) that runs a 7B vision model (qwen2.5vl:7b on Ollama) on the CPU.
Self-contained: copy this folder anywhere and the scripts keep working (reports are saved in `results/` beside them).

## Purpose
Find out why the model ran slowly and tune the laptop for it. Two findings so far:
1. 2026-11-28/29: the CPU was stuck at 400 MHz under load (evidence: `results/evidence/perfcheck-charger-ollama-20261128-103313.txt`).
   A full power cycle fixed it (the controller's "RO" image was a red herring; `...20261129-200536.txt` is the report after).
2. 2026-11-30 to 12-02: with the BIOS limit (200 W over about 28 s) the CPU draws 38-40 W running the model, reaches 198-208 F
   (92-98 C) and throttles. A cap of **26 W over 2 s** is 4-14% faster and 8-27 F (5-15 C) cooler. `num_thread` **12** is the
   fastest in every thread test.

## What is here
| File | Role |
|---|---|
| `perfcheck.sh` | The main check: power source, clock limits, load test, temperatures. Modes `--power`, `--watch`, `--ollama`, `--heat`, `--cap-test`, `--thread-test`. Needs root for power and the controller (`sudo`). |
| `framework-check.sh` | Asks the laptop's own controller (via `framework_tool`) about firmware, fan, charger, charge limit. |
| `powerwatch.sh` | Read-only logger for an unexplained tone and screen brightening on the charger: logs charger, battery and brightness changes, ENTER adds a MARK. Not yet explained (it did not occur while logging, 2026-12-05). |
| `cpu-power-cap.service` | Boot unit: sets the 26 W / 2 s limit, restores the BIOS values when stopped. |
| `cpu-power-cap-check.sh`, `.service`, `.timer` | Once a minute, compare the limit with what the unit set; log and notify on a change. Watch only, never re-applies. |
| `results/evidence/` | The reports kept as evidence (8 files). |
| `results/older-runs.tar.xz` | The other 10 reports, compressed (`tar -xJf`). New reports are saved in `results/`. |

## Evidence kept
| File | Shows |
|---|---|
| `perfcheck-charger-ollama-20261128-103313.txt` | the fault: 399 MHz average under full load |
| `framework-check-20261128-103857.txt` | the controller's report during the fault |
| `perfcheck-charger-20261129-200536.txt` | after the power cycle: 1916 MHz average, 3618 MHz fastest |
| `perfcheck-charger-heat-20261130-062903.txt` | heat test: temperature climb and throttling |
| `perfcheck-charger-captest-20261201-001407.txt`, `...135049.txt` | cap tests (two runs): 30-32 W fastest, 24-26 W within 2-3%, uncapped slower |
| `perfcheck-charger-threadtest-20261201-134320.txt` | threads, uncapped: 12 fastest, 16 worst |
| `perfcheck-charger-threadtest-20261202-081509.txt` | threads under the 26 W cap: 12 fastest (9.13 tokens/s) |

## Install the cap (on the host, as root)
The install and undo commands are in the header of `cpu-power-cap.service`. The checker is installed as
`/usr/local/sbin/cpu-power-cap-check`.

## Moving this folder out of deliverd
Nothing here uses other files in the deliverd repo. The one name that mentions it is the setting `DELIVERD_TEMP_UNIT`
(temperature unit, default F; `--temp-unit` does the same). The paths in the script headers read
`tools/framework-laptop/`; replace that prefix after moving.
