# triplog TUI

A terminal trip log for gig delivery drivers. Start a session, log entries as you work, end the
session, and see $/hour and $/mile. Local-first: it keeps its own SQLite database and needs no server.

## Run

    triplog/tui/build.sh          # ../../dist/triplog-linux-amd64
    triplog -db ~/some.db         # default: <user config dir>/triplog/triplog.db

## Keys

- No session: `s` start (asks for the starting odometer), `q` quit.
- Session: `n` next entry (deliver after a pickup, else pickup), `p` `d` `b` `g` `h` open the form
  for pickup, deliver, break, gas, home. `e` ends the session. `x` deletes the selected entry (asks
  first). `↑↓` select, `q` quit.
- Entry form: `tab`/`↑↓` move between fields, `←/→` change a choice (or press `p d b g h` on the
  Action field), `enter` saves, `esc` cancels. Pay shows on a deliver, expense on gas. Odometer and
  vendor are prefilled from the last entry.
- Logging `home` offers to end the session.

## Data model

Matches `triplog/api/types.go` (the contract shared with `mobile/`). Session: id, started_at,
ended_at, start/end odometer. Entry: id, session_id, occurred_at, odometer, action (`pickup`,
`deliver`, `break`, `gas`, `home`), vendor (`roadie`, `doordash`, `other` or none), lat/lon, address,
pay_cents, expense_cents, note. Times are UTC in the database and local on screen.

## Rate math

`summary.go` ports `triplog/api/summary.go`, and `summary_test.go` is the same table of cases. There
are three copies (api, tui, `mobile/src/summary.ts`); the Go test cases are the shared spec.
Hourly rates use total session time, so breaks count against $/hour. Miles are max minus min
odometer over the entries plus the session's start and end. A rate with a zero denominator shows `-`.

## Sync-ready storage

Every row has a client-generated UUID `id`, an HLC timestamp (`hlc.go`) and a `deleted` tombstone
flag; nothing is hard-deleted, and writes are upserts by id. Planned sync (not built): union by id,
last-writer-wins by HLC on editable fields, swappable transport (LAN HTTP or QR/file first, WebRTC
later), shared with `picr-web`. "One open session" cannot be enforced across offline devices, so
the TUI shows the newest open session and warns when more are open.

## Layout

`types.go` records and validation · `summary.go` rate math · `hlc.go` clock · `store.go` the Store
interface · `sqlite.go` its SQLite implementation · `form.go`, `format.go` input parsing and display ·
`tui.go` the Bubble Tea model · `main.go` flags and startup.
