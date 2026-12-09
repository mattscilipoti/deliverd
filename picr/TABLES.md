# picr's tables: the features each one uses

Written 2026-11-20 as the first step of extracting a table helper. `x` means the table does it; a blank means it does not.
Read from the code (the file named for each), not from the screen.

| # | Feature | Routes | Analysis | Vendor×length | Compare | Open | Palette | Vehicles | Periodic | Working |
|---|---------|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|
| 1 | Heading band (reverse, bold) | x | x | x | x | | | | | |
| 2 | Sort arrow on the heading, in amber (▼ ▲, small ▾ for the verdict) | x | x | | | | | | | |
| 3 | Gray top-3 superscript after each value, per column, whatever the sort (¹ ² ³) | x | x | | | | | | | |
| 4 | A typical-values row (median, middle half, mean) | x | | | | | | | | |
| 5 | Right-aligned numbers, each column as wide as its widest value | x | x | x | x | | | | | x |
| 6 | Columns that appear only when some row has a value (pickup mark, alerts) | x | | | | | | | | |
| 7 | The selected row marked (reverse video, or a `>`) | x | | | | x | x | x | x (focused) | |
| 8 | Rows dimmed or tinted by their state (not enough offers, closed, same vendor, good) | x | x | x | | | | | x (due: yellow) | |
| 9 | A single cell coloured by its level (yellow, red) or by being the better of a pair | x | x | x | x | | | | | |
| 10 | Display-width aware cutting with an ellipsis (wide glyphs, accents) | x | x | x | x | | | | | x |
| 11 | A footnote mark that is not a rank (¹ on a tie-broken value) | x | | | | | | | | |
| 12 | A text cell of styled pieces (the Route name: dim parts, the vendor in blue) | x | | | | | | | | |
| 13 | A trailing free-text column (Notes) | x | | | | | | | | |
| 14 | A marker column (`#` rank, `●` active, `[x]` marked, `▸` folder) | x | | | | x | | x | x | |
| 15 | A caption line (what it is sorted by, what dim means, counts) | x | x | x | x | | | | x | |
| 16 | Notes pinned under the table, below the scroll line | | x | | | | | | | |
| 17 | A scrolling window with a position line (`rows 1-9 of 30`, `lines 3-12 of 60`, `(4-15 of 40)`) | x | x | x | x (drops rows: "… N more") | x | x | | | |
| 18 | Fits the terminal: drops rows or columns by width and height | x | | | x | x | x | | | fixed 8 rows |
| 19 | Highlight of the top 3 by one column (prototype, `t`/`T`) | | x | | | | | | | |

Where each lives: Routes `tui.go` (`tableIn`), `columns.go`, `norm.go`, `route_label.go`, `warnings.go` (badges); Analysis and
Vendor×length `analysis_ui.go` (`groupLines`, `matrixLines`, `analysisFoot`); Compare `compare.go`; Open `open.go`; Palette
`palette.go`; Vehicles `vehicles_ui.go`; Periodic `periodic.go`; Working `breakdown.go`. The helpers they share by copy today:
`padLeft` (norm.go), `padRight` (tui.go), `fit` and `rjust` (analysis_ui.go), `fitCell` (tui.go), `Superscript` (route.go), the
sort-arrow drawing (tui.go, repeated in analysis_ui.go) and the top-3 ranking (`TopBy` for routes, `topGroups` for groups).

Not tables, but they align things the same way: the costs screen (a note column after each field, `costsView`), the form's
columns (`formViewAt`), the panel's tab strip (`panelStrip`) and its Alerts and Activity lists (`panel.go`).

## A helper, as a first design

One value type, built by each screen and drawn once, so the arrows, ranks, widths and ellipses cannot drift apart:

```go
type Table struct {
    Cols  []Col           // heading, align, width rule, how to style a cell, which sort/rank it has
    Rows  []Row           // cells (plain text or styled pieces), a row style, a marker
    Opts  TableOpts       // features 1-19 above, each a bool or a small struct, off by default
    Width, Height int     // 0: no limit
}
func (t Table) Render() (lines []string, foot []string)
```

Features are options so a table asks for only what it uses: `Heading`, `SortArrow{Col, Dir, Small}`, `Ranks{N}` (each column says
whether big or small is best, or none), `Typical`, `Select`, `Dim`, `Window{Pos}`, `FootBelowScroll`, `Highlight`. Plain text cells
are the common case; a styled cell is a string that is already rendered, measured with `lipgloss.Width`.

Suggested order: build it for the Analysis table (it has the fewest special cases and the new highlight prototype), then move the
Vendor×length matrix and Compare onto it, and last the Routes table, whose columns, badges and typical row are the hard part, with the
existing `alerts_table_test.go`, `details_test.go` and `norm_test.go` as the safety net. The lists (Open, Palette, Vehicles) only need
the window and the selected-row marker, and can follow or be left alone.
