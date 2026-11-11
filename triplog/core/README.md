# triplog/core

The shared Go module for the triplog programs: the records (`Session`, `Entry`) and their validation, the
rate math (`Summarize`), the HLC clock, the `Store` interface and its SQLite implementation (schema and
migrations), and the import plan/apply logic. `tui`, `scanin` and the review app use it through the
workspace in `../go.work`. The rules live here once, so the programs cannot drift apart.

Several programs may open one database file at once: `OpenSQLiteAs(path, "review")` gives each its own node
id, and every write takes the write lock first and reads the newest stamp inside it, so a stamp is always
above the one before it, whichever program wrote that.

Planned here (see `../LOG-PROCESSOR-TODO.md`): staging tables written by scanin, publishing verified days
into the real tables, a data directory setting, and backup/restore.

The phone app is TypeScript and cannot use this module; it follows the same records and test cases
(`summary_test.go` is the shared spec for the rate math).
