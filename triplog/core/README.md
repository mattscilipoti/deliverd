# triplog/core

The shared Go module for the triplog programs: the records (`Session`, `Entry`) and their validation, the
rate math (`Summarize`), the session **analysis** (`analysis.go`: gaps with a guessed kind, rule checks, toll targets; moved here from scanin so every UI shows the same; how miles become tax deductible is in [../TAX-MILES.md](../TAX-MILES.md)), the HLC clock, the `Store` interface and its SQLite implementation (schema and
migrations), and the import plan/apply logic, including the gig log picr writes (`gigs.go`). `tui`, `scanin` and the daybook app use it through the
workspace in `../go.work`. The rules live here once, so the programs cannot drift apart.

Several programs may open one database file at once: `OpenSQLiteAs(path, "daybook")` gives each its own node
id, and every write takes the write lock first and reads the newest stamp inside it, so a stamp is always
above the one before it, whichever program wrote that.

`DataDir` resolves the data directory (`-dir`, then `TRIPLOG_DIR`, then `<user config dir>/deliverd/triplog`) holding
`triplog.db` and `scanin/scans/`. It refuses an older layout and prints the move command; nothing is moved for you.

**Chain of evidence** (`evidence.go`): every scan is registered by its SHA-256 when imported (`documents`),
and an append-only log (`evidence`) records what happens next (a row read from a page, changed by a person,
verified, published). Each entry carries the hash of the one before it, so a changed, removed or reordered
entry breaks the chain and `VerifyEvidence` says where.

Planned here (see `../DAYBOOK-TODO.md`): staging tables written by scanin, publishing verified days
into the real tables, a data directory setting, and backup/restore.

The phone app is TypeScript and cannot use this module; it follows the same records and test cases
(`summary_test.go` is the shared spec for the rate math).

`Session.StartFrom` and `EndFrom` ("first entry", "last entry") say a scanned page had no start or end and the import took
it from the page's own entries, so the shift is never left open; analysis lists each as a finding until it is confirmed or
extended from a neighbouring page.

An entry the scan left without a time or a type is stored as read: `Entry.Blank` lists `time` and/or `action`, the value
stays empty (`--:--`, `?` on screen) and `Seq` keeps its place in the scanned log (`OrderEntries`). The rollup (`Summarize`)
counts such an entry's pay, expense and odometer reading but not what needs its time, and reports `Confidence` (the share of
entries with both). `Suggest` (`suggest.go`) proposes a time (by miles between its neighbours, else the middle of the
stretch) or a type (pay means a delivery) with a confidence and a reason; nothing is stored until a person accepts it in
the TUI's Analysis tab. `Blank` stays after the value is filled: the record that it was not on the scan.
