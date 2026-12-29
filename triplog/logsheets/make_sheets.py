#!/usr/bin/env python3
"""Makes the printable blank log sheets for handwriting (PDF, no dependencies):  python3 make_sheets.py
Five designs, one page each: three conventional (1-3) and two unconventional (4-5). Units are points,
origin top-left (converted to PDF's bottom-left on output). Vocabulary follows ../GLOSSARY.md."""
import sys, os

IN = 72
GREY, LIGHT, BLUE = (.45, .45, .45), (.78, .78, .78), (.62, .76, .93)  # BLUE is a scanner drop-out colour

class Sheet:
    def __init__(s, w, h): s.w, s.h, s.c = w, h, []
    def _col(s, g, stroke=True):
        r, gr, b = g if isinstance(g, tuple) else (g, g, g)
        return f"{r:.2f} {gr:.2f} {b:.2f} {'RG' if stroke else 'rg'}\n"
    def line(s, x1, y1, x2, y2, lw=.5, g=GREY):
        s.c.append(f"{s._col(g)}{lw} w {x1:.1f} {s.h-y1:.1f} m {x2:.1f} {s.h-y2:.1f} l S\n")
    def rect(s, x, y, w, h, lw=.5, g=GREY, fill=None):
        if fill is not None: s.c.append(f"{s._col(fill, False)}{x:.1f} {s.h-y-h:.1f} {w:.1f} {h:.1f} re f\n")
        s.c.append(f"{s._col(g)}{lw} w {x:.1f} {s.h-y-h:.1f} {w:.1f} {h:.1f} re S\n")
    def circle(s, cx, cy, r, lw=.6, g=GREY):
        k = .5523 * r; y = s.h - cy
        s.c.append(f"{s._col(g)}{lw} w {cx+r:.1f} {y:.1f} m "
                   f"{cx+r:.1f} {y+k:.1f} {cx+k:.1f} {y+r:.1f} {cx:.1f} {y+r:.1f} c "
                   f"{cx-k:.1f} {y+r:.1f} {cx-r:.1f} {y+k:.1f} {cx-r:.1f} {y:.1f} c "
                   f"{cx-r:.1f} {y-k:.1f} {cx-k:.1f} {y-r:.1f} {cx:.1f} {y-r:.1f} c "
                   f"{cx+k:.1f} {y-r:.1f} {cx+r:.1f} {y-k:.1f} {cx+r:.1f} {y:.1f} c S\n")
    def text(s, x, y, t, size=8, bold=False, g=.25, center=False):
        t = t.replace("\\", "\\\\").replace("(", "\\(").replace(")", "\\)")
        if center: x -= len(t) * size * .27
        s.c.append(f"BT {s._col(g, False)}/{'F2' if bold else 'F1'} {size} Tf {x:.1f} {s.h-y:.1f} Td ({t}) Tj ET\n")
    def save(s, path, *more):
        """Writes this sheet as page 1 and any further Sheets as the following pages."""
        sheets = (s,) + more; n = len(sheets)
        objs = [b"<< /Type /Catalog /Pages 2 0 R >>",
                ("<< /Type /Pages /Kids [%s] /Count %d >>" % (" ".join(f"{7+2*i} 0 R" for i in range(n)), n)).encode(),
                b"", b"", b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
                b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"]
        for i, sh in enumerate(sheets):
            body = "".join(sh.c).encode("latin-1", "replace")
            objs.append(f"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 {sh.w} {sh.h}] /Contents {8+2*i} 0 R /Resources << /Font "
                        f"<< /F1 5 0 R /F2 6 0 R >> >> >>".encode())
            objs.append(b"<< /Length %d >>\nstream\n" % len(body) + body + b"endstream")
        objs[2] = objs[3] = b"null"
        out, offs = bytearray(b"%PDF-1.4\n"), []
        for i, o in enumerate(objs, 1):
            offs.append(len(out)); out += f"{i} 0 obj\n".encode() + o + b"\nendobj\n"
        x = len(out); out += f"xref\n0 {len(objs)+1}\n0000000000 65535 f \n".encode()
        for o in offs: out += f"{o:010d} 00000 n \n".encode()
        out += f"trailer\n<< /Size {len(objs)+1} /Root 1 0 R >>\nstartxref\n{x}\n%%EOF\n".encode()
        open(path, "wb").write(out)

def fieldline(s, x, y, label, w, size=8):
    s.text(x, y - 3, label, size, g=.35); lw = len(label) * size * .5 + 4
    s.line(x + lw, y, x + w, y, .6)

def header(s, title, sub, x0, x1, y=40, odo=True, carrier=True):
    s.text(x0, y, title, 15, True, .15); s.text(x0, y + 12, sub, 7.5, g=.45)
    yy = y + 38
    fieldline(s, x0, yy, "Date", 130); ox = x0 + 150
    if carrier: fieldline(s, ox, yy, "Carrier", 110); ox += 130
    if odo: fieldline(s, ox, yy, "Start odometer (full)", 150)
    fieldline(s, x1 - 70, yy, "Page", 70)
    return yy + 14

def grid(s, x0, y0, cols, rows, rh, head=True, g=LIGHT, hg=GREY, zebra=True):
    """cols: [(label, width)]. The last column's right edge is x0+sum. Returns the x of each column edge."""
    xs = [x0]
    for _, w in cols: xs.append(xs[-1] + w)
    hy = y0
    if head:
        s.rect(x0, y0, xs[-1] - x0, 16, .6, hg, fill=.93)
        for (lab, _), xa in zip(cols, xs): s.text(xa + 3, y0 + 11, lab, 7.5, True, .3)
        y0 += 16
    for r in range(rows):
        y = y0 + r * rh
        if zebra and r % 2: s.rect(x0, y, xs[-1] - x0, rh, 0, 1, fill=.97)
        s.line(x0, y + rh, xs[-1], y + rh, .4, g)
    for xa in xs[1:-1]: s.line(xa, hy, xa, y0 + rows * rh, .4, g)
    s.line(xs[0], hy, xs[0], y0 + rows * rh, .6, hg); s.line(xs[-1], hy, xs[-1], y0 + rows * rh, .6, hg)
    s.line(x0, hy, xs[-1], hy, .6, hg)
    return xs, y0

KEY = "Action:  S start   P pickup   D deliver   X cancel (say why)   B break   G gas   H home        Carrier:  R roadie   DD doordash   WS spark   O other"

# 1. Ledger: one entry per line, the way the pages are written now, with the columns printed.
def sheet1():
    """Two pages for the two sides of one sheet of paper (flip on the long edge). The margins are mirrored:
    the wider one is at the binding edge, which is the left on the front and the right on the back."""
    def page(back):
        s = Sheet(612, 792); wide, narrow = .75 * IN, .5 * IN
        x0, x1 = (narrow, 612 - wide) if back else (wide, 612 - narrow)
        y = header(s, "Driver log", "One entry per line. First line of the day: full odometer. After that the last 3 digits are enough.", x0, x1, carrier=False)
        cols = [("Time", 52), ("Odo", 50), ("Act", 34), ("Carrier", 32), ("Place / note", 0), ("Pay $", 52), ("Exp $", 48)]
        cols[4] = (cols[4][0], (x1 - x0) - sum(w for _, w in cols))
        grid(s, x0, y + 4, cols, 25, 25.5)
        s.text(x0, 770, KEY, 6.2, g=.4); s.text(x0, 780, "Exp $ = toll, parking or gas paid out of pocket. Write the pay when you deliver.", 6.2, g=.4)
        return s
    page(False).save("1-ledger.pdf", page(True))

# 2. Odometer pairs: one line per drive, with the category ticked on the spot (IRS-style mileage log).
def sheet2():
    s = Sheet(612, 792); x0, x1 = .75 * IN, 612 - .5 * IN
    y = header(s, "Mileage log", "One line per drive: odometer at the start and at the end. Tick the category while you remember.", x0, x1, odo=False)
    cols = [("Odo from", 52), ("Odo to", 52), ("Time out", 44), ("Time in", 44), ("From  >  to", 0), ("commute", 40), ("business", 42), ("personal", 42)]
    cols[4] = (cols[4][0], (x1 - x0) - sum(w for _, w in cols))
    xs, y0 = grid(s, x0, y + 4, cols, 24, 27)
    for r in range(24):
        for k in (5, 6, 7): s.rect((xs[k] + xs[k + 1]) / 2 - 5, y0 + r * 27 + 9, 10, 10, .6, GREY)
    s.text(x0, 770, "Home <> work area counts: write it down even when no job is on it.   Odo is the full number.", 6.2, g=.4)
    s.save("2-mileage.pdf")

# 3. Gig sheet (landscape): one row per delivery, pickup and deliver side by side, then the day's start and end.
def sheet3():
    s = Sheet(792, 612); x0, x1 = .5 * IN, 792 - .5 * IN
    y = header(s, "Delivery log", "One row per delivery: write the pickup, then fill in the deliver half when you get there. Gas, breaks and cancels go in the note.", x0, x1)
    cols = [("#", 20), ("Carrier", 46), ("Store / pickup place", 120), ("P time", 44), ("P odo", 40), ("Deliver to (street / area)", 120),
            ("D time", 44), ("D odo", 40), ("Pay $", 44), ("Toll / exp $", 50), ("Note", 0)]
    cols[-1] = ("Note", (x1 - x0) - sum(w for _, w in cols))
    xs, y0 = grid(s, x0, y + 4, cols, 15, 28)
    for r in range(15): s.text(x0 + 10, y0 + r * 28 + 18, str(r + 1), 7, g=.55, center=True)
    yy = y0 + 15 * 28 + 18
    s.text(x0, yy, "Day started", 8, True); fieldline(s, x0 + 55, yy, "at (home / work area)", 120); fieldline(s, x0 + 190, yy, "time", 60); fieldline(s, x0 + 260, yy, "odo", 70)
    s.text(x0 + 360, yy, "Day ended", 8, True); fieldline(s, x0 + 415, yy, "at (home / work area)", 120); fieldline(s, x0 + 550, yy, "time", 60); fieldline(s, x0 + 620, yy, "odo", 70)
    s.save("3-delivery.pdf")

# 4. Circle-the-code: print the action and carrier choices on every line; circle instead of writing letters.
def sheet4():
    s = Sheet(612, 792); x0, x1 = .6 * IN, 612 - .45 * IN
    y = header(s, "Circle log", "Write the time and the odometer. Circle the action and the carrier. Write only what is unusual.", x0, x1)
    acts = ["S", "P", "D", "X", "B", "G", "H"]; cars = ["R", "DD", "WS", "O"]; bw = 22
    cols = [("Time", 46), ("Odo", 40), ("Action", bw * 7), ("Carrier", bw * len(cars) + 6), ("Place / note", 0), ("Pay $", 42), ("Exp $", 40)]
    cols[4] = (cols[4][0], (x1 - x0) - sum(w for _, w in cols))
    xs, y0 = grid(s, x0, y + 4, cols, 25, 25.5, zebra=False)
    for r in range(25):
        cy = y0 + r * 25.5 + 12.75
        for i, a in enumerate(acts):
            cx = xs[2] + 11 + i * bw; s.circle(cx, cy, 8.5, .5, LIGHT); s.text(cx, cy + 2.6, a, 7.5, True, .35, center=True)
        for i, a in enumerate(cars):
            cx = xs[3] + 12 + i * bw; s.circle(cx, cy, 8.5, .5, LIGHT); s.text(cx, cy + 2.6, a, 6.5 if len(a) > 1 else 7.5, True, .35, center=True)
    s.text(x0, 772, "S start   P pickup   D deliver   X cancel   B break   G gas   H home        R roadie   DD doordash   WS spark   O other", 6.2, g=.4)
    s.save("4-circle.pdf")

# 5. Boxed digits: one digit per box in a drop-out blue, with corner marks, so a scan reads cleanly.
def sheet5(boxcol=BLUE, name="5-boxed.pdf", sub="One digit per box. Blue boxes vanish when scanned dark. Keep strokes inside the boxes."):
    s = Sheet(612, 792); x0, x1 = .6 * IN, 612 - .5 * IN
    y = header(s, "Boxed log", sub, x0, x1)
    m, L = 14, 18
    for cx, cy, dx, dy in ((m, m, 1, 1), (612 - m, m, -1, 1), (m, 792 - m, 1, -1), (612 - m, 792 - m, -1, -1)):
        s.line(cx, cy, cx + dx * L, cy, 1.5, 0); s.line(cx, cy, cx, cy + dy * L, 1.5, 0)
    bx = 15.5; rh = 31; n = 20
    cols = [("Time", 4 * bx + 20), ("Odo (last 3)", 3 * bx + 12), ("Act", bx + 14), ("Carrier", 2 * bx + 12), ("Place / note", 0), ("Pay $", 4 * bx + 22), ("Exp $", 4 * bx + 22)]
    cols[4] = (cols[4][0], (x1 - x0) - sum(w for _, w in cols))
    xs, y0 = grid(s, x0, y + 4, cols, n, rh, g=boxcol, hg=GREY, zebra=False)
    def boxes(xa, ry, k, gap_after=None, sep=None):
        x = xa + 6
        for i in range(k):
            s.rect(x, ry + 6, bx - 2, rh - 12, .6, boxcol); x += bx
            if sep and i + 1 == gap_after: s.text(x - 1.5, ry + rh / 2 + 4, sep, 9, True, .5); x += 6 - 6
    for r in range(n):
        ry = y0 + r * rh
        # time HH:MM
        x = xs[0] + 5
        for i in range(4):
            s.rect(x, ry + 6, bx - 2, rh - 12, .6, boxcol); x += bx
            if i == 1: s.text(x + 3, ry + rh / 2 + 4, ":", 11, True, .5, center=True); x += 8
        boxes(xs[1], ry, 3); boxes(xs[2], ry, 1); boxes(xs[3], ry, 2)
        for k in (5, 6):
            x = xs[k] + 5
            for i in range(4):
                s.rect(x, ry + 6, bx - 2, rh - 12, .6, boxcol); x += bx
                if i == 1: s.text(x + 3, ry + rh - 8, ".", 14, True, .5, center=True); x += 8
    s.text(x0, 772, "S start  P pickup  D deliver  X cancel  B break  G gas  H home      R roadie  DD doordash  WS spark  O other    First line of the day: odometer in full above.", 6, g=.4)
    s.save(name)

# 6. Comb: for a black-only printer. No boxes and no baseline: only thin light-grey ticks between the digit spaces,
# so the page stays mostly white and the handwriting is the darkest thing on it. Two pages (front and back of one
# sheet, flip on the long edge) with mirrored margins, like sheet 1.
def sheet6():
    def page(back):
        s = Sheet(612, 792); wide, narrow = .75 * IN, .5 * IN
        x0, x1 = (narrow, 612 - wide) if back else (wide, 612 - narrow)
        y = header(s, "Comb log", "One digit per space between the ticks. First line of the day: full odometer. After that the last 3 digits.", x0, x1, carrier=False)
        m, L = 14, 18
        for cx, cy, dx, dy in ((m, m, 1, 1), (612 - m, m, -1, 1), (m, 792 - m, 1, -1), (612 - m, 792 - m, -1, -1)):
            s.line(cx, cy, cx + dx * L, cy, 1.5, 0); s.line(cx, cy, cx, cy + dy * L, 1.5, 0)
        bx = 15.5; rh = 31; n = 20
        cols = [("Time", 4 * bx + 20), ("Odo (last 3)", 3 * bx + 12), ("Act", bx + 14), ("Carrier", 2 * bx + 12), ("Place / note", 0), ("Pay $", 4 * bx + 22), ("Exp $", 4 * bx + 22)]
        cols[4] = (cols[4][0], (x1 - x0) - sum(w for _, w in cols))
        xs, y0 = grid(s, x0, y + 4, cols, n, rh, g=LIGHT, hg=GREY, zebra=False)
        def comb(x, ry, k):  # k digit spaces: ticks between them only
            for i in range(1, k): s.line(x + i * bx - 1, ry + 9, x + i * bx - 1, ry + rh - 7, .4, LIGHT)
            return x + k * bx
        for r in range(n):
            ry = y0 + r * rh
            x = comb(xs[0] + 5, ry, 2); s.text(x + 1, ry + rh / 2 + 4, ":", 11, True, .6, center=True); comb(x + 8, ry, 2)
            comb(xs[1] + 5, ry, 3)
            for k in (5, 6):
                x = comb(xs[k] + 5, ry, 2); s.text(x + 1, ry + rh - 9, ".", 14, True, .6, center=True); comb(x + 8, ry, 2)
        s.text(x0, 772, "S start  P pickup  D deliver  X cancel  B break  G gas  H home      R roadie  DD doordash  WS spark  O other", 6, g=.4)
        return s
    page(False).save("6-comb.pdf", page(True))

# 7. Ledger with hint ticks: sheet 1's columns exactly, plus short ticks at the bottom of Time, Odo, Pay and Exp
# (no baseline). Only a suggestion of where the digits go: Time HH:MM, Odo 4 digits, Pay and Exp 3.2 (5 digits).
# Two pages for the two sides of one sheet, mirrored margins, like sheet 1.
def sheet7():
    def page(back):
        s = Sheet(612, 792); wide, narrow = .75 * IN, .5 * IN
        x0, x1 = (narrow, 612 - wide) if back else (wide, 612 - narrow)
        y = header(s, "Driver log", "One entry per line. First line of the day: full odometer. After that the last 4 digits.", x0, x1, carrier=False)
        cols = [("Time", 52), ("Odo", 50), ("Act", 34), ("Carrier", 32), ("Place / note", 0), ("Pay $", 52), ("Exp $", 48)]
        cols[4] = (cols[4][0], (x1 - x0) - sum(w for _, w in cols))
        rh = 25.5
        xs, y0 = grid(s, x0, y + 4, cols, 25, rh)
        def ticks(col, ry, k, sep=None, after=0):  # k digit spaces in the column; sep (":" or ".") drawn after digit `after`
            gap = 6 if sep else 0; w = xs[col + 1] - xs[col]; d = (w - 6 - gap) / k; base = ry + rh - 5; x = xs[col] + 3
            for i in range(1, k):
                if sep and i == after: continue  # the separator marks this boundary
                x = xs[col] + 3 + i * d + (gap if sep and i >= after else 0)
                s.line(x, base - 4, x, base, .5, .45)
            if sep: s.text(xs[col] + 3 + after * d + gap / 2, base + (0 if sep == ":" else 1), sep, 9, True, .5, center=True)
        for r in range(25):
            ry = y0 + r * rh
            ticks(0, ry, 4, ":", 2); ticks(1, ry, 4); ticks(5, ry, 5, ".", 3); ticks(6, ry, 5, ".", 3)
        s.text(x0, 770, KEY, 6.2, g=.4); s.text(x0, 780, "Exp $ = toll, parking or gas paid out of pocket. Write the pay when you deliver.", 6.2, g=.4)
        return s
    page(False).save("7-ledger-ticks.pdf", page(True))

if __name__ == "__main__":
    os.chdir(os.path.dirname(os.path.abspath(__file__)))
    for f in (sheet1, sheet2, sheet3, sheet4, sheet5, sheet6, sheet7): f()
    sheet5(.8, "5b-boxed-grey.pdf", "One digit per box. Light grey boxes: a black-only printer dithers them, a dark-threshold scan should drop them.")
    print("wrote the pdfs in", os.getcwd())
