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

The phone app (Kotlin, in `../phone`) uses this module through gomobile, so it has the same records and rules
(`summary_test.go` is the shared spec for the rate math).

## Who wrote a row last

Every row's stamp (hlc) ends with the node id of the program that wrote it, and a node id made now starts with that
program: `phone:<uuid>`, `tui:<uuid>`, `scanin:<uuid>`. `WriterKinds()` reads the stamps of the live shifts and entries and
returns the program by row id; nothing extra is stored or synced. A database that already has a node id keeps it, with the
program put in front on the next open (`tui:<old id>`), so its new writes carry the program too. Its older stamps have no
program in them: on its own database they are remembered in `meta` (`node_kind:<id>`), so those rows still resolve there;
another device's rows under such an old id have no known writer and are left out until the row is edited. The merge rule is unchanged (a stamp is
still compared as text), so the longer node ids only change which device wins an exact tie.

## Sync

Each device publishes its whole database as one snapshot, encrypted, into a private GitHub repository the owner controls,
and merges the others'. The format, the encryption and the GitHub calls are the module
`github.com/mattscilipoti/local-first-repo-sync/reposync-go`, imported at the tag `reposync-go/v0.3.0` (a Go update is a
deliberate step: its exported names may change before 1.0, and no `replace` is committed). It is **experimental and not
independently security-reviewed**; trip data holds places and odometer readings, so it is not for sensitive data.

- **Where:** `syncstate.go` (the rows and `triplog-sync/1`: `EncodeSyncState`, `MergeSyncState`) has no network and no
  dependency; `syncadapter/` connects it to the module's `App` interface (`appId` `triplog`, permanent: it is part of the key).
- **Shared:** every shift, entry and gig, tombstones included (a deleted row left out would come back on another device).
  **Not shared:** `documents` (the scans), `evidence` (a chain per database), `meta`, and `gigs.session_id` (the link
  between a gig and a shift is local to a device: a merge keeps the local link of a gig it has and gives a new gig none).
- **Names:** the snapshot says `shift` for what this package still calls a `Session` (a glossary shift is the record; a
  glossary session is a business stretch inside one that analysis derives and nothing stores), and `shiftId` for an entry's
  link; the shift's tax facts are `shift.tax`. The local rename (`Session` to `Shift`, the table, about 57 files) is a
  separate job and does not block sync. Stored names are permanent: the snapshot's names are settled here before anything writes them.
- **Merge is per row**, last writer by `hlc` (plain text comparison, the same in every program). Every row has one hlc, so if
  two devices edit different fields of one entry, one of the two edits is lost. That is accepted. An equal hlc is the same
  write and changes nothing; a tombstone with the higher hlc deletes; a live row with the higher hlc brings the row back (a
  later edit). Merging twice, or in any order, ends in the same rows. Every stamp read reaches the clock and the stored
  newest stamp (`meta.last_hlc`), so the next local stamp is above it. A merge runs in one transaction: a failure writes nothing.
- **Schema:** `triplog-sync/1`; unknown fields are ignored. `triplog-sync/N` above what a build reads is refused with
  `reposync.ErrStateFromNewerApp` having written nothing (the file is reported "update the app"); any other schema is an
  ordinary error. Change the schema in two releases: first one that reads the new schema and still writes the old, then one that writes the new.
- **Evidence:** a merge that changes rows appends one `sync.merged` evidence record (counts only, never row content), so
  the log shows rows changed without a person acting. The `evidence` tables themselves are not merged.
- **What counts as "this device changed" (R8):** every edit through `SQLiteStore.write` (`PutSession`, `PutEntry`,
  `DeleteSession`, `DeleteEntry`, and `PutGig`, which is a gig arriving from picr) records `meta.sync_dirty` in the same
  transaction, and the Runner calls the device's `MarkChanged` at the start of a round that finds it. The mark lives in
  the database, so an edit made offline is still published after a restart; the Runner clears it once a round has written this device's
  file (whatever that round says about other devices' files), and `SyncPublished(stamp)` only when no newer edit has been made. A merge, evidence, documents and `LinkGig` never set it, so a round that only merged writes nothing. A second
  program writing the same file (scanin, the review app) goes through `write` too, so its edits mark the database and are published on the next round that finds the mark.
- **A failed `Encode` writes nothing** (`Encode() ([]byte, error)`, reposync-go v0.2.0). If the database cannot be read,
  the adapter returns the error and no state; the round writes nothing, ends as status `unexpected` (the reason is in its
  detail; the words say the entries are safe and it is not the owner's to fix), and the unpublished mark stays, so the
  next round tries again. Nothing turns the error into an empty or partial snapshot.
- **Unpublished edits:** the database's mark is how an edit is noticed, whichever program made it. The Runner passes it to the
  module (`MarkChanged`) when it opens for writing and before each round, and clears it once
  `Device.HasUnpublishedChanges()` is false. The module saves its own copy of that with the connection, so it survives a
  restart. An edit made before the move to v0.3.0 is still covered, because the database's mark was already saved.
- **A link for another key** is refused (`link-replaces-connection`) until the owner agrees: both apps warn that the key
  held now may be saved nowhere else and offer to save a recovery record first.
- **One Runner for both apps:** `syncadapter.Runner` owns the device, the one lock around it (`reposync.Device` is for one
  goroutine), when a round publishes, the status and the words for each code; the phone wraps it in JSON for gomobile
  (`phone/sync.go`) and the TUI calls it (`tui/sync_*.go`). The sync tests run against the module's fake of
  GitHub (`reposynctest`, plus a small test-only wrapper in `host_test.go` for a slow link or a public repository); they are
  only as faithful as that fake.
- **Concurrency:** the Runner's lock covers a round, setup, join and the recovery record, so a screen must not call those
  on its own thread while a round may be running. `Status`, `Link` and `SnapshotBytes` never wait for a round. Several programs open one SQLite file (`OpenSQLiteAs`: a busy timeout and
  immediate transactions), so a snapshot or a merge waits for another program's write instead of failing.

`Session.StartFrom` and `EndFrom` ("first entry", "last entry") say a scanned page had no start or end and the import took
it from the page's own entries, so the shift is never left open; analysis lists each as a finding until it is confirmed or
extended from a neighbouring page.

An entry the scan left without a time or a type is stored as read: `Entry.Blank` lists `time` and/or `action`, the value
stays empty (`--:--`, `?` on screen) and `Seq` keeps its place in the scanned log (`OrderEntries`). The rollup (`Summarize`)
counts such an entry's pay, expense and odometer reading but not what needs its time, and reports `Confidence` (the share of
entries with both). `Suggest` (`suggest.go`) proposes a time (by miles between its neighbours, else the middle of the
stretch) or a type (pay means a delivery) with a confidence and a reason; nothing is stored until a person accepts it in
the TUI's Analysis tab. `Blank` stays after the value is filled: the record that it was not on the scan.
