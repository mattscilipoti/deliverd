#!/usr/bin/env python3
"""Size estimate for obdx's planned time-series store (see ../DATA-STORE.md).

Builds one simulated awake-day from the planned channel mix, measures real SQLite
file sizes for the raw and decoded layouts, then simulates many months with a random
number of awake hours per day. Change the PARAMETERS below as we learn more and rerun:

    python3 design/sizing.py

The data is synthetic: byte patterns are far more regular than a real car's, so only
the row sizes (which depend on layout, not on values) are trustworthy; compression
ratios are not measured here.
"""
import os, random, sqlite3, statistics, tempfile

# ---- PARAMETERS (edit and rerun) -------------------------------------------------
AWAKE_HOURS = (4, 12)        # awake hours per day are drawn uniformly from this range
FAST_INTERVAL_S = 1.0        # fast category: one reading of each fast channel per interval
N_FAST = 5                   # coolant, rpm, speed, load, throttle
SLOW_INTERVAL_S = 30.0       # slow category
N_SLOW_STD = 5               # ambient, voltage, intake air, run time, hybrid-ECU coolant
N_SLOW_BLOCKS = 7            # hybrid-ECU candidate blocks (raw only)
BLOCK_PAYLOAD = (5, 12)      # bytes of a candidate block's payload (range, from probe2.log)
SESSION_ROWS_PER_DAY = 40    # odometer, DTCs, ... a few per trip
ADAPTER_REQ_PER_S = 10.5     # conservative; measured 2026-11-12 (obdx -capabilities), see sampling.AdapterReqPerS
DECODED_KNOWN_SHARE = 1.0    # share of std channels that also get a decoded row
SEED = 7
# ----------------------------------------------------------------------------------
random.seed(SEED)

def readings_per_awake_second():
    return N_FAST / FAST_INTERVAL_S + (N_SLOW_STD + N_SLOW_BLOCKS) / SLOW_INTERVAL_S

def decoded_value(ch):
    """A realistic decoded value: whole numbers except rpm (quarter steps) and voltage (thousandths).
    SQLite stores a whole-number REAL as a small integer on disk, so this matters for size."""
    if ch == 2:
        return random.randint(0, 12800) / 4
    if ch == 11:
        return random.randint(11000, 14800) / 1000
    return float(random.randint(0, 110))

def build_day_rows(hours):
    """(ts_ms, channel, payload) raw rows and (ts_ms, channel, value) decoded rows for one day."""
    raw, dec = [], []
    t0 = 1731340000000
    secs = int(hours * 3600)
    for s in range(secs):
        ts = t0 + s * 1000 + random.randint(0, 80)
        if s % int(FAST_INTERVAL_S) == 0:
            for ch in range(1, N_FAST + 1):
                raw.append((ts + ch * 150, ch, bytes([0x41, ch, random.randint(0, 255)] + ([random.randint(0, 255)] if ch == 2 else []))))
                dec.append((ts + ch * 150, ch, decoded_value(ch)))
        if s % int(SLOW_INTERVAL_S) == 0:
            for k in range(N_SLOW_STD):
                ch = 10 + k
                raw.append((ts + 900 + k * 150, ch, bytes([0x41, ch, random.randint(0, 255)])))
                dec.append((ts + 900 + k * 150, ch, decoded_value(ch)))
            for k in range(N_SLOW_BLOCKS):
                ch = 30 + k
                n = random.randint(*BLOCK_PAYLOAD)
                raw.append((ts + 2000 + k * 150, ch, bytes([0x61, ch] + [random.randint(0, 255) for _ in range(n)])))
    return raw, dec

def sqlite_size(rows, ddl):
    d = tempfile.mkdtemp()
    p = os.path.join(d, "t.db")
    c = sqlite3.connect(p)
    c.execute("pragma journal_mode=wal")
    c.execute(ddl)
    c.executemany("insert into r values(?,?,?)", rows)
    c.commit(); c.execute("pragma wal_checkpoint(truncate)"); c.close()
    n = os.path.getsize(p); os.remove(p); os.rmdir(d)
    return n

RAW_DDL = "create table r(ts integer, ch integer, payload blob, primary key(ch, ts)) without rowid"
DEC_DDL = "create table r(ts integer, ch integer, value real, primary key(ch, ts)) without rowid"

if __name__ == "__main__":
    rate = readings_per_awake_second()
    print(f"plan: {N_FAST} fast channels every {FAST_INTERVAL_S:g} s + {N_SLOW_STD + N_SLOW_BLOCKS} slow channels every {SLOW_INTERVAL_S:g} s")
    print(f"  = {rate:.2f} readings per awake second = {100 * rate / ADAPTER_REQ_PER_S:.0f}% of the measured adapter ceiling ({ADAPTER_REQ_PER_S} requests/s)")
    raw, dec = build_day_rows(8)
    raw_b = sqlite_size(raw, RAW_DDL)
    std_dec = [r for r in dec]
    dec_b = sqlite_size(std_dec, DEC_DDL)
    print(f"\nmeasured on an 8-hour simulated day ({len(raw):,} raw rows):")
    print(f"  raw table     {raw_b / 1e6:5.1f} MB = {raw_b / len(raw):.0f} bytes/row")
    print(f"  decoded table {dec_b / 1e6:5.1f} MB = {dec_b / len(dec):.0f} bytes/row ({len(dec):,} rows)")
    raw_row, dec_row = raw_b / len(raw), dec_b / len(dec)
    n_std = N_FAST / FAST_INTERVAL_S + N_SLOW_STD / SLOW_INTERVAL_S
    months = []
    for m in range(2000):
        total_raw = total_dec = 0.0
        for d in range(30):
            h = random.uniform(*AWAKE_HOURS)
            total_raw += h * 3600 * rate * raw_row + SESSION_ROWS_PER_DAY * 60
            total_dec += h * 3600 * n_std * DECODED_KNOWN_SHARE * dec_row
        months.append((total_raw, total_dec))
    raws = sorted(m[0] / 1e6 for m in months); decs = sorted(m[1] / 1e6 for m in months)
    pct = lambda a, q: a[int(q * (len(a) - 1))]
    mean_h = sum(AWAKE_HOURS) / 2
    day_rows = mean_h * 3600 * rate
    print(f"\nawake {AWAKE_HOURS[0]}-{AWAKE_HOURS[1]} h/day (mean {mean_h:g} h): about {day_rows:,.0f} raw rows/day, {day_rows * 30 / 1e6:.1f} million/month, {day_rows * 365 / 1e6:.0f} million/year")
    print(f"monthly raw file (2000 simulated months): median {pct(raws, .5):.0f} MB, 5th-95th percentile {pct(raws, .05):.0f}-{pct(raws, .95):.0f} MB, max {raws[-1]:.0f} MB")
    print(f"monthly decoded file: median {pct(decs, .5):.0f} MB, 5th-95th {pct(decs, .05):.0f}-{pct(decs, .95):.0f} MB")
    print(f"per year: raw about {pct(raws, .5) * 12 / 1000:.1f} GB, decoded about {pct(decs, .5) * 12 / 1000:.1f} GB")
    worst_month = AWAKE_HOURS[1] * 3600 * rate * raw_row * 31 / 1e6
    print(f"worst case month (31 days at {AWAKE_HOURS[1]} h): raw {worst_month:.0f} MB")
