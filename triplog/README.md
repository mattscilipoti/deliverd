# triplog

Logs delivery sessions (pickups, deliveries, breaks, gas) and computes pay, expenses, miles and rates.

- `core/`: the shared Go module: records, rate math, analysis, the HLC clock and the SQLite store.
- `tui/`: Go terminal app. It is local-first with its own SQLite database (see `tui/README.md`).
- `phone/`: Kotlin app on the Pixel for one-tap logging, with the Go core (see `phone/README.md`).
- `scanin/`: reviews scanned handwritten logs (see `scanin/README.md`).

**Sync** (phone first, TUI next): each device publishes its whole state, encrypted, as one file in a private GitHub
repository you own, and merges the other devices' files. There is no server, and devices need not be online together.
The wire format and the GitHub calls are the module `reposync-go` (pinned at tag `v0.1.0`; see `core/README.md`). It is
**experimental and not independently security-reviewed**, and trip data holds places and odometer readings: do not treat
it as safe for sensitive data. How it works, which rows are shared and which are not: `core/README.md` ("Sync");
the phone's screen, storage and triggers: `phone/README.md`; the TUI's commands and key: `tui/README.md` ("Sync").

**Removed 2026-12-11:** the Go + Postgres (Neon) API and the Expo phone app. Neither was in use, and the
Expo app had drifted from the Kotlin app. They are in git at the tag `expo-app-last`
(`git show expo-app-last:triplog/api`, `git show expo-app-last:triplog/mobile`). A future cross-platform app
should start from the Kotlin app and the core, not from that code.

## Building

`triplog/build.sh` builds every program here (any directory with a `build.sh` and a `go.mod`) whose source
changed since it was last built, and skips the rest. `-n` shows what it would build, `-f` rebuilds
everything, and an architecture (`amd64` or `arm64`) can be given. A change to `core` rebuilds everything
that uses it; a change to a test file rebuilds nothing. Binaries go to `dist/`.

## Developing without touching real data

Programs built by `triplog/build.sh` use **real data**. Everything else (`go run .`, `go test`, a plain
`go build`) defaults to **development data**: `triplog/devdata/` in the source tree, which is gitignored and
holds its own database, scans, drafts and caches, so developing never touches your real records. Both modes
print which one they are in, and `where` says too. To choose explicitly: `-dev` forces development data (also
on a built program, where it uses `<config dir>/deliverd/triplog-dev`) and `-prod` forces real data from a `go run`.
`-dir DIR` (or `TRIPLOG_DIR`) names a data directory outright and wins over both.

To play with fake data, from `triplog/scanin/`: `go run . seed` makes two fake scanned pages and their drafts
in `devdata/` (synthetic handwriting-like pages with a smudged time, a struck-out time, a missing odometer, a
missing time, an X, a toll note and a long gap; no real handwriting), then `go run . serve`. `seed` refuses to
run on real data and never overwrites a draft you have worked on. The dev directory is disposable: delete it to
start over. The TUI's `go run .` uses the same dev database; log fake entries by hand, or import scanin's
export (`go run . export`, then `go run . -import ../scanin/devdata/export/import.json` from `triplog/tui`).
Tests use temporary directories.

The first time a program needs a data directory or database that does not exist, it lists what it will create
and asks for a yes before creating anything (`-yes` answers for you, for scripts).
