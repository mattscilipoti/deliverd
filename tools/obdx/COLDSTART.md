# Cold-start protocol (draft 1, 2026-11-16)

How the head-gasket watch decides what counts as a cold start. Every number here is **provisional** (a starting guess, not a Toyota spec) unless a source is named. Temperatures: F first, C in parens.

## Why this exists
Cold-start misfire or rattle is the most-cited early sign of Gen 3 Prius head-gasket trouble, but it has other causes (EGR clogging, and a Toyota software bulletin for cold-start misfire on some 2013-2016 models). So the watch needs a strict, shared definition of "cold start" to compare like with like over weeks.

## What the recorder data looks like [observed, obdx-2026-11.db, 3.5 days]
- 155 engine starts (`rpm` 0 to above 0). Almost all are the hybrid engine restarting mid-drive with coolant above 140 F (60 C).
- `run_time` counts through engine stops and restarts and resets only at a new ready cycle (23 s on Nov 13 07:09, 64 s on Nov 14 16:45, 79 s on Nov 16 08:33). It separates a new drive from a mid-drive restart.
- Time since the last engine-on reading is a gap in the data, not proof the engine was off: the recorder often starts mid-drive (Nov 14 13:52 and Nov 16 08:12 had `run_time` of 172 s and 628 s at the first sample).
- Clean cold start so far: **Nov 13 07:09**, coolant 57 F (14 C), ambient 46 F (8 C), about 9 h off (confirmed by the owner). Only about 2 s of the start itself was recorded.
- Nov 16 around 07:00: the owner started cold, but the recorder's first data is 07:23 (adapter 12.0 V, ignition on, no engine start) and the next session begins at 08:12, mid-drive. That start was **not recorded**.

## Definitions
1. **Drive start**: `run_time` drops below its previous sample, or a session's first `run_time` is under 60 s. If the first `run_time` is more than 60 s larger than the time since the first `rpm` above 0, the recorder joined mid-drive: report "missed", never "cold".
2. **Cold start**: the first engine start of a drive where coolant is **at most 14 F (8 C) above ambient**. This is a difference from ambient, not a fixed temperature, so it works in summer (ambient 90 F (32 C), cold means coolant up to 104 F (40 C)). Same rule as `startup.go` (`-endc` logic). Provisional.
3. **Cool start**: first start of a drive above that difference but below the warm-up band. Logged, kept apart from cold starts. Cutoff open until there is more data.
4. **Warm restart**: any mid-drive engine restart. Never compared with cold starts.
5. **Data quality**: a start needs `coolant` within 2 s and `ambient` within 120 s. Otherwise "unclear" (not cold, not warm).
6. **Misfire window**: events and codes are tied to the first 2 minutes after a cold start. No published source gives this number (checked 2026-11-16); it is a guess. Forum reports describe the symptom as severe cold-start rattle that clears quickly and may not repeat for weeks, so the window must be reviewed once misfire data exists.

## Why starts were missed (owner, 2026-11-16)
Until the recorder became a service, the owner sometimes forgot to start recording or to open the laptop before starting the car. The late wake-ups in the data above come from that, not from a recorder fault. **Decision: do not change the recorder's wake-up yet.** Re-check how many cold starts the service catches after a few weeks of data.

## Known gaps
- Mode 06 misfire counters are not recorded (never tried on the car), so right now only P0300 to P0304 codes can mark a misfire.
- The first seconds of a start are only partly captured. Fast coolant and `rpm` sampling happens once the recorder is awake; a recorder started after key-on misses the start.
- A Toyota cold-start misfire software bulletin exists for some 2013-2016 Prius family models (see sources). Whether this car has had it is unknown. Ask a dealer; it changes how to read a cold-start misfire.

## Sources
- [Prius cold-start misfire codes guides, go-parts.com](https://www.go-parts.com/garage/obd-p0300-toyota-prius-v-2012-2016) (aftermarket retailer: commercial interest, low weight)
- [Toyota TSB T-SB-0010-12 (PriusChat attachment)](https://attachments.priuschat.com/attachment-files/2015/11/97923_T-SB-0010-12.pdf)
- [NHTSA-posted Toyota bulletin](https://static.nhtsa.gov/odi/tsbs/2016/MC-10134238-9999.pdf)
- [Cold-start rattle clears quickly, PriusChat](https://priuschat.com/goto/post?id=3575382) (forum observation, not a spec)

Not yet read in full: I used search-result summaries only, so these are leads to verify, not confirmed facts.

## Implementation
`health/coldstart` ([coldstart.go](health/coldstart/coldstart.go), tests in coldstart_test.go) implements the definitions above. `Detect` takes the rpm, coolant, ambient and run_time series and returns labelled starts; `Load` reads them through `store.Reader`. Thresholds live in `Params` (`Default()` is draft 1).

Run over the real file on 2026-11-16 (3.5 days): 1 cold (Nov 13 07:09, as the owner confirmed), 4 cool (first start of a drive, coolant 135 to 165 F (57 to 74 C) at ambient 43 to 52 F (6 to 11 C), so warm restarts after a short stop), 3 missed (Nov 14 13:52, Nov 16 08:12 and 09:07), 146 restarts.

## Next
Wire into the watch (CLI report, cold-start warm-up time, misfire DTCs).
