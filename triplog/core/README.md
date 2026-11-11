# triplog/core

The shared Go module for the triplog programs: the records (`Session`, `Entry`) and their validation, the
rate math (`Summarize`), the HLC clock, the `Store` interface and its SQLite implementation (schema and
migrations), and the import plan/apply logic. `tui`, `scanin` and the review app use it through the
workspace in `../go.work`. The rules live here once, so the programs cannot drift apart.

Planned here (see `../LOG-PROCESSOR-TODO.md`): staging tables written by scanin, publishing verified days
into the real tables, an HLC node id per program with the stamp read inside the write transaction, a data
directory setting, and backup/restore.

The phone app is TypeScript and cannot use this module; it follows the same records and test cases
(`summary_test.go` is the shared spec for the rate math).
