# triplog/core

The shared Go module for the triplog programs: the records (`Session`, `Entry`) and their validation, the
rate math (`Summarize`), the session **analysis** (`analysis.go`: gaps with a guessed kind, rule checks, toll targets; moved here from scanin so every UI shows the same; how miles become tax deductible is in [../TAX-MILES.md](../TAX-MILES.md)), the HLC clock, the `Store` interface and its SQLite implementation (schema and
migrations), and the import plan/apply logic, including the gig log picr writes (`gigs.go`). `tui`, `scanin` and the daybook app use it through the
workspace in `../go.work`. The rules live here once, so the programs cannot drift apart.

Several programs may open one database file at once: `OpenSQLiteAs(path, "daybook")` gives each its own node
id, and every write takes the write lock first and reads the newest stamp inside it, so a stamp is always
above the one before it, whichever program wrote that.

`DataDir` resolves the data directory (`-dir`, then `TRIPLOG_DIR`, then `<user config dir>/triplog`) holding
`triplog.db` and `scans/`.

**Chain of evidence** (`evidence.go`): every scan is registered by its SHA-256 when imported (`documents`),
and an append-only log (`evidence`) records what happens next (a row read from a page, changed by a person,
verified, published). Each entry carries the hash of the one before it, so a changed, removed or reordered
entry breaks the chain and `VerifyEvidence` says where.

Planned here (see `../DAYBOOK-TODO.md`): staging tables written by scanin, publishing verified days
into the real tables, a data directory setting, and backup/restore.

The phone app is TypeScript and cannot use this module; it follows the same records and test cases
(`summary_test.go` is the shared spec for the rate math).
