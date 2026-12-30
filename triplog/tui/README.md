# triplog TUI

A terminal trip log for gig delivery drivers. Start a session, log entries as you work, end the
session, and see $/hour and $/mile. Local-first: it keeps its own SQLite database and needs no server.

## Run

    triplog/tui/build.sh          # ../../dist/triplog-linux-amd64
    triplog -db ~/some.db         # default: <user config dir>/deliverd/triplog/triplog.db

## Keys

- **Who wrote it last:** when sync is set up, each shift (history) and entry (session list, expenses) line ends with an icon for the program that last wrote it: 📱 the phone, 💻 the TUI. Write it here and the icon becomes 💻; the phone edits it and it becomes 📱. A row with no icon was last written by a device before node ids carried the program, so its writer is unknown; the next edit of it gives it one. Without sync there are no icons (every row would be this program's).
- **Times** are shown and typed in the computer's local time zone (the `TZ` variable, else the system's) and stored in UTC.
- **Reviewing and correcting a past session:** on the history page select it and press `enter`. It opens on the session
  screen marked **from history**, with the same keys for its entries (`n p d b g h c r o E e x`); `esc` or `tab` goes
  back to history. A new entry there starts at the session's end with no odometer reading (the car is not read), its
  time must be inside the session, and logging home does not ask to end anything.
- **`s` edits a session itself**, a past one or the open one: start, end, start and end odometer, carrier, vehicle and
  what it paid (times as `2026-11-02 09:05`; the open session has no end, `S` ends it). A field you leave alone keeps
  its value. Refused: an end before the start, a time in the future, a start or end that would leave an entry outside,
  an end odometer below the start.
- **`x` deletes an empty session** (one with no entries), after asking: on the history page for the selected one, or on
  the session screen, open or from history. A session with entries is refused; delete its entries first. Gigs linked to
  it are kept. With sync, it is deleted on the other devices too.
- `tab` walks the pages: history, expenses, analysis, sync, **about**, back to the session. The **about page** shows where the data is (database and its size, data directory, scans, car readings, gigs file, how to back up), the sync repository, device and last sync, how many sessions, entries and gigs there are and their dates, totals of finished sessions, and which program is running. It never shows the sync key or token. The **sync page** shows the state in words and its code, **when it last synced** (local date and time, and how long ago), what the last round cost (seconds and requests), the repository, this device, whether edits are waiting to go out, and the size of this database's copy; while a round runs it counts up how long it has run and which request it is waiting for. `y` there syncs now. Without sync set up it says how to start.
- Any time (once sync is set up): `y` sync now. The title shows `sync ok`, `sync...`, `sync: edits waiting`, `sync offline` or the problem's code.

- No session: `s` start, `q` quit. The start prompt asks for the session's **carrier** (`←/→`, `tab` to
  the odometer; it defaults to the last carrier used) and the starting odometer. A session's carrier
  is the default for its entries; an entry can choose another.
- Session: `n` next entry (deliver after a pickup, else pickup), `p` `d` `b` `g` `h` `c` open the form
  for pickup, deliver, break, gas, home, cancel. `e` edits the selected entry (same form, saved over the same entry; its position and address are kept). `S` ends the session. `x` deletes the selected entry (asks
  first). `↑↓` select, `q` quit.
- Entry form: opens on Action. `tab`/`↓` and `↑` move between fields; `↑` from Action reaches Time.
  - Time: defaults to now. Type another (`15:45`, `3:45 PM`, `6/2 15:45`, `2026-11-02 09:05`) to
    backdate; it must be inside the session and not in the future. A bare time means the latest such
    moment not in the future.
  - Action: `←/→`, or press `p d b g h c`.
  - Reason (cancel only): why the delivery was canceled: `customer`, `no-show`, `unavailable`, `closed`,
    `address` or `other` (then say why in Note). Optional but encouraged, so `c` opens with the
    cursor on it. A cancel can carry pay (a cancellation fee). To cancel a delivery you already
    logged, `e` it and press `c` on Action.
  - Carrier: the delivery company (`roadie`, `doordash`, `spark` (Walmart Spark), `other`, or none), `←/→`. Prefilled from the last entry.
  - Vendor: the store or place, free text. Grayed suggestions come from vendors you used before, most
    used first; `tab` takes one, and with none showing it moves on.
  - Odometer: defaults to the car's OBD reading (see below), else the last recorded one. A reading
    only replaces a default you haven't touched, and only if it is not below the last record.
  - Pay (on pickup and deliver, in case you know it at pickup; enter a
    delivery's pay once, because the totals add up every entry), Note.
  - Expenses come in two kinds. **Gas** is its own action (`g`) with just an Expense $ row; it is never
    reimbursed. **Tolls, parking and other expenses** belong to the trip that caused them (a pickup,
    delivery or cancel), so they can be reimbursed with it: a trip has one pay and any number of
    expenses, usually none or one. On a trip's form the **Expense** row (kind: `←/→` or `t` `p` `o`,
    or none) and **Expense $** add the first one: type an amount and it is a toll unless you pick
    another kind (a kind with no amount is refused). More take a few steps: select the trip (or one of
    its expenses) in the list and press `E`, which opens on the amount (toll) so the usual one is a
    number and `enter`. Expenses show under their trip as `↳ toll`. `e` on a trip edits its first
    expense in the same rows (clear the amount and set the kind to none to remove it, and it says when
    there are more); `e` on an expense edits that one (time, kind, amount, note), keeping what the
    Expenses screen recorded. Deleting a trip deletes its expenses.
  - `enter` saves, `esc` cancels.
- History: `tab` (from the session screen or the idle screen) opens the review of finished sessions,
  newest first: start and end time, hours, miles, gross, gross per hour and carrier, with the
  selected session's detail below (start and end place, expenses, net, break and active time). Above
  the list, the same totals by carrier and overall. `↑↓` select, `tab` or `esc` goes back. A session
  counts toward its own carrier; its hours exclude gaps marked off, as on the session screen.
  The details give the first origin (`Store, City, ST`, from the first pickup) and the final destination
  (the last delivery's address). The home state (`-home-state`, or `TRIPLOG_HOME_STATE`, default `MD`)
  is left off, so only places away from home show a state. Addresses show only when entries have one
  (the TUI does not ask for one yet).
- Analysis: `tab` from Expenses (`tab` again returns to the session). One session at a time (`←/→`, open
  first, then newest first): the time split (duration, break, off, waiting, relocating, delay), money and
  rates, the **gaps** of 90 minutes or more between entries with a guessed kind and its reason, and the
  **checks** (order, odometer, carrier, tolls). `↑↓` select a gap, `enter` takes the guess, `1-6` set it
  (worked, waiting, relocating, delay, off, unknown), `u` clears it. An entry the scan left **blank** (no time or
  no type) is listed under "Blank on the scan" with a suggested value, how sure analysis is and why; `n`/`p`
  choose one and `a` accepts it, which stores the value as verified. Nothing is filled in until you do. A
  session with such entries shows a **confidence** (the share of entries that have both time and type): the
  rollup counts what it can (pay, expense, odometer) and leaves out what needs the missing value. Every time a blank is filled (here
  or in the entry form) the suggestion is logged next to the value you chose, in the chain of evidence. **Review
  the suggestion confidences periodically**: `triplog -suggestions` prints each rule's hit rate against the
  confidence it states, and the median miss for times. The stated numbers are first guesses; change them in
  `core/suggest.go` when the hit rates say so (a rule with under about 10 decisions is only a hint). The logic is
  `triplog/core/analysis.go` and `suggest.go`.
- Expenses: `tab` from History opens the expenses screen (`tab` goes on to Analysis). Almost every
  expense can be paid back (tolls, parking and other trip expenses are; gas is not, so it only shows with `a`), so each one is tracked: **to request**, **requested** (waiting),
  **received**, or **not reimbursable**. The summary shows expenses, reimbursed and unreimbursed, and the
  amounts to request, requested and not reimbursable (plus any short-paid). The list shows the
  **reimbursable** expenses (any status), oldest first, with a Vendor column (the toll plaza, else the
  trip's store); `a` switches to every expense, newest first, where a not reimbursable one stays marked `✗`. Keys: `r` requested, `R` received (each asks for the time, defaulting to now; received
  also asks the amount, defaulting to the whole expense, so a short payment can be entered); received
  without a request fills the request with the same time. `n` marks an expense not reimbursable (again to
  undo; it leaves the reimbursable list but still counts against net pay), `u` clears requested and
  received. With 100 columns or more the list shows Expense, Reimbursed and Owed; narrower shows only
  Owed (expense less reimbursed). The list scrolls under a fixed header, like History.
- **Net pay and reimbursement.** Net is gross less expenses, plus what has been reimbursed: once a
  reimbursement is received it no longer counts against net pay (the session screen and History say
  "(reimbursed $X)"). A requested expense still counts until it is received; a not reimbursable one always
  does, and a short payment leaves the shortfall counted.
- Logging `home` offers to end the session.

## Data model

Matches `triplog/api/types.go` (the contract shared with `mobile/`). Session: id, started_at,
ended_at, start/end odometer. Entry: id, session_id, occurred_at, odometer, action (`pickup`,
`deliver`, `break`, `gas`, `home`, `cancel`), reason (cancel only), carrier (`roadie`, `doordash`, `spark`, `other` or none), vendor (free text), lat/lon, address,
pay_cents, expense_cents, note. Times are stored in UTC and shown in local 24-hour time. `carrier` is
called `vendor` in `api/` and `mobile/`, and they have no store field, `cancel` action or reason yet; reconcile when sync is built.

## Where the data lives

The database is `triplog.db` in the **data directory**, which also holds the scanned pages in `scanin/scans/`. The
directory is chosen by `-dir`, else the `TRIPLOG_DIR` environment variable, else `<user config dir>/deliverd/triplog`;
`-db` overrides just the database file. Built with `triplog/build.sh` it uses your real data; run with `go run .` it uses development data (`triplog/devdata/`), and `-dev` / `-prod` switch. `triplog -where` prints what it resolved and what is there. The
data directory is outside the code repository and is backed up separately.

## Optional entry fields

Seven more nullable columns on an entry, none of which an entry logged live needs: `ended_at` (when an
entry that lasted stopped; none means it ends at the next entry), `gap_kind` (what the stretch since the previous
entry was: `worked`, `waiting`, `relocating` or `delay`, all worked time, or `off`, not worked; none: undecided), `expense_kind`
(`gas` or `toll`), `follow_up` (free text: why the entry needs a later look, such as a toll to assign to a
delivery), and for entries imported from handwritten logs `source` (`scan`), `source_ref` (such as
`20261102_log#r7`) and `read_confidence` (0-100). Existing databases gain the columns on open.
The rate math uses `gap_kind` and `ended_at` (see Rate math).

## Import

`triplog -import file.json` reads a file written by `scanin export` (format `triplog-import/1`) and prints
what it would do: one line per new or changed entry (with the fields that changed), the stored entries the
file no longer has (kept, never deleted), and any errors. It writes nothing until you add `-apply`, and a
file with any error imports nothing. Ids come from the file, so importing it again changes nothing, and
re-exporting a corrected page updates its entries in place. An imported entry that was deleted in triplog
comes back on the next apply. Unknown fields in the file are refused.

    triplog -db ~/some.db -import ../scanin/export/import.json
    triplog -db ~/some.db -import ../scanin/export/import.json -apply

## Rate math

`triplog/core/summary.go` ports `triplog/api/summary.go`, and its `summary_test.go` is the same table of cases. There
are three copies (api, tui, `mobile/src/summary.ts`); the Go test cases are the shared spec.
Hourly rates use total session time, so breaks count against $/hour. Miles are max minus min
odometer over the entries plus the session's start and end. A rate with a zero denominator shows `-`.

Two optional fields refine it (the api and mobile copies do not have them yet, so the TUI's cases are
the spec for them):

- `ended_at` is when an entry stopped. A break with none runs to the next entry, as before; one with an
  end stops there, and the time after it is ordinary session time. No entry runs past the next one, so no
  minute counts twice.
- `gap_kind` says what the stretch from the end of the previous entry (or the session start) to this
  entry was. `off` is not worked: that time is left out of the hours and the odometer miles driven in it
  out of the miles, so $/hour and $/mile use what remains. `worked`, `waiting`, `relocating` and `delay`
  are worked time and stay in; the last three are also totalled and shown ("Waiting … · relocating … ·
  delay …") so time between jobs can be reported. A gap after a break starts where the break ends; after
  a break with no end it adds nothing, since the break already ran to it. None (undecided) changes
  nothing. The session view shows "Left out as gaps" when there is one.

Breaks still count against $/hour. Active time is the session less breaks and gaps.

Net is gross less expenses plus reimbursed (`reimbursed_cents`, set with `reimbursed_at`): an expense that was
paid back no longer costs anything. `not_reimbursable` and `requested_at` only track the process.

## Check a database (before and after a change)

`triplog [flags] check [DATABASE ...]` prints what a database holds: shifts (live, ended, open, deleted, first and last
start), entries (live and deleted, by action), the money added up over live entries, gigs, live entries with no live shift,
and a short code for the list of shift ids and one for entry ids (equal lists give equal codes). It opens the file
**read-only**: it never creates, migrates or stamps anything, so it is safe on the real database and on a copy pulled from
the phone, and it reads databases from before newer columns existed. With no argument it checks the database triplog
would open (dev data under `go run`, real data from a release build or `-prod`). With two databases it also says how they
overlap by id and how many live shifts and entries they would come to merged (a row live on one and deleted on the other
is settled by the later write, which this does not know). Use it to write the numbers down before an upgrade or the first
sync and compare after; the phone's database is read from a copy (`adb exec-out run-as triplog.phone cat files/triplog.db`).
(Shifts left deleted with live entries show up as "no live shift": the development seed does that.)

A file that is not a readable SQLite database (damaged, cut short, a wrong file, a `-wal` copy without its `-shm`), or one
without the shifts and entries tables, is an **error** (exit 1), never a report of zeros. A line names the programs (`tui`,
`phone`, `scanin`) whose node id in the database has no prefix yet, or says the database is already upgraded and whether
sync edits are unpublished. Each program rewrites only its own id when it opens the database, so `scanin` can stay listed
after the TUI has opened it.
**`check` is the only command that is certain to change nothing.** Every other command, including `sync status` and `sync
link`, opens the database first, and that open upgrades an older database in place, so take the "before" numbers with `check`.
`sync help` does not open it.

## Sync-ready storage

Every row has a client-generated UUID `id`, an HLC timestamp (`triplog/core/hlc.go`) and a `deleted` tombstone
flag; nothing is hard-deleted, and writes are upserts by id. Sync (see "Sync" below): union by id, last-writer-wins by
HLC per row, through a private GitHub repository. "One open session" cannot be enforced across offline devices, so
the TUI shows the newest open session and warns when more are open.

## Sync

Syncs this database with the phone and any other device through a private GitHub repository you own: each device publishes
its whole state, encrypted, as one file, and merges the others' (no server). The format, the merge and which rows are
shared and which are not: `../core/README.md` ("Sync"); the phone's side: `../phone/README.md`. **Experimental, not
independently security-reviewed; trip data holds places and odometer readings, so do not treat it as safe for sensitive
data.** Merge is per row: if two devices edit different fields of one entry, the later edit wins and the other is lost.

Commands (global flags go before `sync`: `triplog -prod sync now`):

| Command | What it does |
| --- | --- |
| `sync setup [owner/name]` | Start syncing on the **first** device. Asks first (it makes a new secret key). Refuses a repository that already holds synced data: join instead. Prints the link for the other devices only to a terminal; when the output is piped or logged it prints nothing secret and points to `sync link`. |
| `sync join [LINK\|-]` | Join a sync another device started. `-` (or no argument at a terminal) reads the link from stdin, which keeps the key out of shell history. On a database that already syncs with another repository or key (a mistyped link too, when you then paste the right one) nothing changes until you agree: it warns that the key held now may be saved nowhere else, offers to save a recovery record of it to a file, then asks. `-yes` answers yes and saves no record. |
| `sync token` | Give this machine a new GitHub token for the repository it already syncs with (after one expires or is rejected). The key stays. |
| `sync now` | One round now: publish this database's changes, then merge the others'. |
| `sync status` | The state in words and its code, repository, last synced, unpublished edits, snapshot size. No network (a new process says "not checked in this run" until `now`). |
| `sync link` | Print the link for another device. **It carries the key** (anyone holding it who can read the repository can decrypt); it does not carry the token. |
| `sync record save FILE` / `record restore FILE [-replace]` | Save or restore the recovery record (the key, not the token). The file is mode 0600 and is never overwritten. **Keep it outside this machine**, like a password. |
| `sync stop` | Forget the repository, key and token on this machine. The data and the device id stay. |
| `sync replace` | Publish this machine's data over its own unreadable file, only when `status` says it can. |

- **Which repository and token:** development data (`go run`, `-dev`) uses `$REPO_NAME_REPOSYNC_DATA_DEV` and `$REPO_TOKEN_REPOSYNC_DATA_DEV`; real data (a release build, `-prod`) uses `..._DELIVERD`. All six variables are required by the devcontainer (`.devcontainer/check-dependencies.sh`). The token is never an argument (it would show in process lists): it is read from the variable, else a hidden prompt. Make it fine-grained, limited to that one repository, with **Contents: Read and write**.
- **Where it is kept:** `<database file>.sync.json` beside the database, for example `triplog.db.sync.json` (so each database file has its own connection, and development and real data never share one): the device id, the key, the token and the counters, mode 0600, outside the repository, never committed. That protects against other users and a stray copy of the repository; it does **not** protect against malware or anything else running as you, or a backup that includes it. Keep the file out of backups you do not trust.
- **One at a time:** while the TUI is syncing, `sync setup`, `join`, `now`, `token`, `stop`, `replace` and `record restore` are refused (close the TUI first; `status`, `link` and `record save` work: they read a copy and write nothing). A second TUI on the same database runs without sync and says so. The lock is `<database file>.sync.json.lock`, taken by the module when the settings are opened.
- **The selection stays put:** when a background round brings changes, the selected entry stays selected.
- **In the screen:** a round runs when the program starts, every 15 s when you have unsent edits, at least every 60 s (a poll that finds nothing costs one conditional request), on `y`, and once more at exit if edits are waiting. Rounds run in the background; the screen never waits for GitHub, and works offline (edits go out later; they are marked in the database, so a restart does not lose them). Rows other devices changed appear in the list at once, or when you close the form you are in. After a rate limit it sends nothing until the time GitHub gave.
- **Not tested:** nothing has run against real GitHub from the TUI yet (the tests use the module's fake of its API, which is only as faithful as that fake), nor with the phone. Snapshot size on the real database is unmeasured: `sync status` shows it.

## Layout

The records, validation, rate math, HLC clock, Store interface, SQLite store and import live in the shared
module `triplog/core` (see its README); `core.go` here aliases them so the TUI reads as before.
`form.go`, `format.go` input parsing and display · `tui.go` the Bubble Tea model · `import_cli.go` the
`-import` command · `main.go` flags and startup.

## Reading the odometer from the car

While a session is open, triplog asks the recorder over its control socket (`<db dir>/obdx.sock`) to read the
odometer every 90 s (`odo-fast`, 30 minute time to live, renewed every 10 minutes); ending the session sends
`odo-normal`, and if triplog dies the recorder returns to its normal rate by itself. Without a recorder
nothing happens and the odometer is read live.

When a form opens (new entry, start, end), the TUI first looks in the obdx recorder's database
(`~/.local/share/obdx/db`, `-obdx-db DIR`, `off` skips it) for an odometer recorded in the last 2 minutes
(`-odo-age`); the answer is instant. With none that fresh it runs `obdx -odo` in the background
(`tools/obdx`, BLE to the OBD adapter, about 10 s) and shows "reading OBD…" beside the odometer.
Only one read runs at a time because the adapter takes one connection. It needs the host's
Bluetooth and the car awake. `-obdx PATH` names the executable; by default it looks for `obdx` on
PATH, then beside `triplog`; `-obdx off` disables it. Without it the odometer defaults to the last
recorded reading, as before.

## Gigs accepted in picr

When you mark a gig Accepted in picr, picr appends a record to the exchange file
`<user config dir>/deliverd/exchange/gigs.jsonl` (`~/.config/deliverd/exchange/gigs.jsonl` on Linux).
triplog reads it at start and every few seconds (only when the file changed), through `triplog/core`
(`gigs.go`). With development data (`go run`) it is off unless `-gigs PATH` is given; `-gigs off` disables it.

- **A recent gig** (accepted within 12 hours) **starts a session for its carrier**, unless the open
  session already has that carrier, in which case it joins it. An open session with no carrier takes
  the gig's. With sync set up, a sync round runs before the import, so the gig can join a shift opened on the phone
  (offline, it imports anyway). A gig for another carrier than the open session starts its own session. The banner says
  which happened ("A gig accepted in picr STARTED a new roadie session at 09:50"), and **`u` undoes it**
  (removes the session it started, or takes the carrier back); `esc` keeps it. Undo ends once you log an
  entry, and is refused if the session has entries. The gig stays recorded, so it is not redone.
- **An older gig** (for example picr's backfill of past acceptances) is only stored: it starts nothing.
- **Pay and miles are what the gig quoted.** They are listed under the session header ("Gig 09:50
  Roadie: CVS, quoted $45.50, 12.5 mi  Largo, MD → Bowie, MD") and never added into gross or miles.
- **Edits and un-accepting in picr** update or remove the gig. Records merge by id, the highest hlc wins,
  and a tombstone stops an older live record from bringing a gig back. Importing twice changes nothing.
- `triplog -import-gigs` prints what the file would do; add `-apply` to write it.

The record is one JSON object per line, appended by picr: `id` (uuid), `hlc` (`%013d-%04x-<node>`,
as in `core/hlc.go`), `deleted`, `accepted_at` (UTC), `carrier` (required), `vendor`, `pay_cents`,
`miles`, `deliveries`, `origin`, `destination`, `notes`, `source`. A blank line, a line that does not
parse, unknown fields and a last line without a newline (still being written) are ignored. Carrier
names map to `roadie`, `doordash`, `spark` (also "Walmart Spark" or "Spark Driver") or `other`. Nothing writes to the file but picr.

## Merging two shifts

`triplog merge FROM INTO` moves every entry (and gig) of shift FROM into shift INTO and deletes FROM. The ids are those
`triplog check` prints, or their first characters. INTO keeps its own details and takes FROM's where it has none; its
start becomes its first entry's time. Without `-apply` it only says what it would do; `-apply` goes before the word
`merge`. With sync set up, applying syncs before and after. With `go run`, add `-prod` for your real data.
