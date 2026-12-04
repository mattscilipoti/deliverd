#!/usr/bin/env python3
"""review-drive.py: reviews one car's phone database after a drive and says what is there, what is missing and what looks wrong.

    review-drive.py <obdx-YYYY-MM.db> [--car prius|gas] [--session N]

Pull the database first (with the recorder stopped, or the -wal and -shm files beside it):
    adb exec-out run-as obdx.logger cat files/<car folder>/obdx-2026-12.db > obdx-2026-12.db   (and -wal, -shm)
files/garage.json says which folder is which car. The checks are the first-connection list in OBD-NOTES.md 11.3: the VIN and
the build, the sessions, which plan channels answered (and which did not), the odometer against the distance driven, the
hybrid blocks and inverter temperatures, the ready voltage, the cold start, gaps in the fast series and trouble codes.
It reads only; it never changes the database. Everything it prints is computed from the file; the judgement lines say
"check" where a person must compare with the dash or another app.
"""
import sqlite3, sys, datetime

args = [a for a in sys.argv[1:] if not a.startswith("--")]
opt = {a.split("=")[0]: (a.split("=")[1] if "=" in a else "") for a in sys.argv[1:] if a.startswith("--")}
if not args:
    sys.exit(__doc__)
car = opt.get("--car", "prius")
db = sqlite3.connect(f"file:{args[0]}?mode=ro", uri=True)
q = lambda s, p=(): db.execute(s, p).fetchall()
ts = lambda ms: datetime.datetime.fromtimestamp(ms / 1000, datetime.timezone.utc).strftime("%Y-%m-%d %H:%M:%S")

PRIUS = ["coolant", "rpm", "speed", "load", "throttle", "ambient", "voltage", "intake_air", "run_time", "coolant_hybrid",
         "odometer", "dtc_stored", "dtc_pending", "dtc_permanent", "hv_2101", "hv_2161", "hv_2162", "hv_2170", "hv_2171",
         "hv_2174", "hv_2175", "mg1_inv", "mg2_inv", "inv_coolant"]
GAS = ["coolant", "rpm", "speed", "load", "throttle", "ambient_ecu", "voltage", "intake_air", "run_time", "map",
       "fuel_trim_st", "fuel_trim_lt", "timing", "maf", "dtc_stored", "dtc_pending", "dtc_permanent"]
expect = PRIUS if car == "prius" else GAS

print("== markers: vin and build")
for ts_, kind, detail in q("SELECT ts,kind,detail FROM markers WHERE kind IN ('vin','build') ORDER BY ts"):
    print(f"  {ts(ts_)}  {kind}: {detail}")
vins = [d for (_, k, d) in q("SELECT ts,kind,detail FROM markers WHERE kind='vin'") for d in [d.replace('vin: ', '')]]
for v in set(vins):
    if len(v) == 17:
        print(f"  VIN {v}: model-year character {v[9]} (C = 2012, D = 2013): check it against the car")

sessions = q("SELECT id,start_ts,end_ts,trigger,note FROM sessions ORDER BY id")
if "--session" in opt and opt["--session"]:
    sessions = [s for s in sessions if s[0] == int(opt["--session"])]
print(f"== sessions ({len(sessions)})")
for sid, s, e, trig, note in sessions:
    print(f"  #{sid} {ts(s)} to {ts(e) if e else 'open'}  {((e or s) - s) // 60000} min  [{trig}] {note}")
lo, hi = min(s[1] for s in sessions), max((s[2] or s[1]) for s in sessions)

def series(name, lo=lo, hi=hi):
    return q("SELECT d.ts,d.value FROM decoded d JOIN channels c ON c.id=d.ch WHERE c.name=? AND d.ts BETWEEN ? AND ? ORDER BY d.ts", (name, lo, hi + 60000))

print("== plan channels: did they answer?")
missing = []
for n in expect:
    rows = series(n)
    raw = q("SELECT count(*) FROM raw r JOIN channels c ON c.id=r.ch WHERE c.name=? AND r.ts BETWEEN ? AND ?", (n, lo, hi + 60000))[0][0]
    if rows:
        v = [r[1] for r in rows]
        print(f"  ok       {n:15s} {len(rows):6d} rows  {min(v):.1f} .. {max(v):.1f}")
    elif raw:
        print(f"  raw only {n:15s} {raw:6d} rows (stored undecoded)")
    else:
        missing.append(n)
        print(f"  MISSING  {n:15s} no rows")
if missing:
    print(f"  -> {len(missing)} channel(s) with no rows: the car may not answer them (or the recorder never asked): {', '.join(missing)}")

print("== odometer against the distance driven")
odo, spd = series("odometer"), series("speed")
km = sum(v * (b - a) / 3.6e6 for (a, v), (b, _) in zip(spd, spd[1:]) if 0 < b - a <= 5000)
mi = km / 1.609344
if odo:
    print(f"  odometer rows: {len(odo)}, first {odo[0][1]:.0f} at {ts(odo[0][0])}, last {odo[-1][1]:.0f} at {ts(odo[-1][0])}  (+{odo[-1][1] - odo[0][1]:.0f} mi)")
else:
    print("  no odometer rows (a Prius should have them: CAN ID 611, once at +30 s then every 10 min)")
print(f"  speed integrated: {mi:.2f} mi (the odometer moves in whole miles, so a short drive can differ by 1). CHECK the first odometer value against the dash.")

print("== voltage and the ready state")
v = series("voltage")
if v:
    vals = [r[1] for r in v]
    ready = sum(1 for x in vals if x >= 13.5)
    print(f"  {len(vals)} readings, {min(vals):.1f} .. {max(vals):.1f} V; {ready} at or above the 13.5 V ready threshold. CHECK that the ready state shows around the moment the car goes READY.")

if car == "prius":
    print("== hybrid blocks and inverter temperatures (compare with Car Scanner / Dr. Prius)")
    for n in ("coolant", "coolant_hybrid", "mg1_inv", "mg2_inv", "inv_coolant"):
        rows = series(n)
        if rows:
            print(f"  {n:15s} first {rows[0][1]:.0f}, last {rows[-1][1]:.0f}, max {max(r[1] for r in rows):.0f} C")
    c, h = {r[0] // 1000: r[1] for r in series("coolant")}, series("coolant_hybrid")
    diffs = [r[1] - c[r[0] // 1000] for r in h if r[0] // 1000 in c]
    if diffs:
        print(f"  hybrid-ECU coolant minus engine-ECU coolant: mean {sum(diffs)/len(diffs):+.1f} C (the 2013 car read about +0.5)")

print("== cold start")
cool, amb = series("coolant"), series("ambient" if car == "prius" else "ambient_ecu")
if cool and amb:
    print(f"  first coolant {cool[0][1]:.0f} C, first ambient {amb[0][1]:.0f} C: " + ("a cold start (within 8 C)" if cool[0][1] - amb[0][1] <= 8 else "not a cold start (engine already warm)"))

print("== gaps in the 1 s series (over 2.5 s)")
gaps = [(a, b - a) for (a, _), (b, _) in zip(cool, cool[1:]) if b - a > 2500]
print(f"  {len(gaps)} gap(s)" + "".join(f"\n    {ts(a)}  {d/1000:.1f} s" for a, d in gaps[:12]) + ("\n  (a 5.6 s gap near +30 s is the odometer capture, by design)" if gaps else ""))

print("== trouble codes")
for n in ("dtc_stored", "dtc_pending", "dtc_permanent"):
    rows = series(n)
    if rows:
        print(f"  {n:14s} {len(rows)} checks, max count {max(r[1] for r in rows):.0f}")
        if max(r[1] for r in rows) > 0:
            for t, text in q("SELECT d.ts,d.text FROM details d JOIN channels c ON c.id=d.ch WHERE c.name=? ORDER BY d.ts", (n,)):
                print(f"    {ts(t)}  {text}")

print("== summaries the recorder wrote")
for (blob,) in q("SELECT json FROM summaries ORDER BY rowid")[:5] if q("SELECT name FROM sqlite_master WHERE name='summaries'") else []:
    print("  " + str(blob)[:300])
