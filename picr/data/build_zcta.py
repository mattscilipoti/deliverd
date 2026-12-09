"""Builds zcta.csv.gz from the Census Bureau's ZCTA Gazetteer file.

Source: https://www2.census.gov/geo/docs/maps-data/data/gazetteer/<year>_Gazetteer/<year>_Gaz_zcta_national.zip
Usage:  python3 -I build_zcta.py <year>_Gaz_zcta_national.txt zcta.csv.gz
Each output line is: ZIP,latitude,longitude,land area in square miles.
"""
import csv, gzip, sys

src, dst = sys.argv[1:3]
with open(src, newline="") as f, gzip.open(dst, "wt", compresslevel=9, newline="\n") as out:
    rows = csv.reader(f, delimiter="|")
    header = [h.strip() for h in next(rows)]
    i = {h: header.index(h) for h in ("GEOID", "ALAND_SQMI", "INTPTLAT", "INTPTLONG")}
    n = 0
    for r in rows:
        r = [c.strip() for c in r]
        out.write(f"{r[i['GEOID']]},{float(r[i['INTPTLAT']]):.4f},{float(r[i['INTPTLONG']]):.4f},{float(r[i['ALAND_SQMI']]):.1f}\n")
        n += 1
print(n, "ZIPs")
