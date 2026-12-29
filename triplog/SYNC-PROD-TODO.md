# Converting production triplog to GitHub sync: checklist

Goal: the real phone app (`triplog.phone`) and the real TUI (real data) sync through one private repository, with
**no trip data lost or duplicated**. This is an **upgrade** of devices on a version from before sync: they hold local data
and none of them syncs yet. Upgrade in place (nothing here needs an uninstall), then start the first sync. As of 2026-12-28 (`reposync-go` v0.3.0) nothing here has been run against real
data, and sync has never run against real GitHub or between a real phone and the TUI: section 0.5 does that first, on
development data. Tick a box only when you have seen the result. The sync format is **experimental and not independently security-reviewed**: your logs hold places and
odometer readings.

`triplog check` prints what a database holds (see `tui/README.md`, "Check a database"). It opens the file read-only
and never creates or changes anything. It is how every "same as before" gate below is decided.

## Where each thing lives: the host and the dev container are different machines

Run **every command in this checklist on the host**, in a host terminal, from the repository's `triplog/` directory. The
real databases, the phone's USB cable, the release `triplog` build and `adb` are there. In the dev container `~` is
`/home/vscode`, a different directory from your host home, so:

| What | Where | Visible in the dev container? |
|---|---|---|
| Real TUI database `~/.config/deliverd/triplog/` | host home | **no** |
| Backups `~/triplog-backups/` (databases, phone tars) | host home | **no** (the container's `~/triplog-backups/` is a different, empty place) |
| Logs `triplog/sync-logs/` and `triplog/sync-evidence/chain.log` | the repository, shared by both | **yes**, so an AI session in the container can read them |
| The code, this checklist | the repository | yes |

- Paths like `~/triplog-backups/...` below always mean the **host** home. Never run these commands in the container: `go run`
  there uses development data, and `~/triplog-backups/` would be a different directory.
- An AI session in the container sees the logs, not the backups or the real databases. The logs hold the `check` numbers
  and id codes, which is what decides every gate; ask for a file from the host only when a log is not enough.
- The evidence branch's worktree (`triplog/sync-logs/`) is created on the host, so its git pointer holds the host's path.
  Inside the container `git -C triplog/sync-logs ...` may fail with a path error until `git worktree repair` is run there;
  the log files themselves stay readable. Run `./sync-log.sh verify` on the host.

## Logging: every step leaves a file a person or an AI can review

Run each command through `./sync-log.sh` (from `triplog/`) so its output is saved, with the command, time, git commit
and exit code, as one numbered plain-text file in `triplog/sync-logs/` (override with `SYNC_LOG_DIR`). That directory is git-ignored: the
logs hold your real counts, money and dates, and the repository is public, so they are never committed or pushed. They stay
in the workspace so an AI session in the container can read them; the database backups stay in the **host's** `~/triplog-backups/`:

    ./sync-log.sh LABEL COMMAND [ARGS...]   e.g.  ./sync-log.sh A1-tui-check triplog -prod check
    ./sync-log.sh note LABEL "TEXT"         e.g.  ./sync-log.sh note gate-A2 "A2 equals A1: same counts and id codes"
    ./sync-log.sh list                      the index, one line per step

- Use the labels from this list (A1, B1, C1, A2, B2, ...), so the files sort and read as the story of the conversion.
- Note every gate result and every decision with `note`, including "stopped here because ...".
- Steps that print the key or take a token or link (`sync link`, `sync record save`, `sync join LINK`) are **refused** by
  the wrapper on purpose. Run them by hand, then log the result with `note` (for example "link shown, joined phone OK").
  A log whose output looks like a GitHub token, a sync link or a recovery record is deleted; the token may still have shown on screen once, so keep tokens
  out of anything you run through it. Never copy a link or a token into a note.
- For things the wrapper cannot run (taps on the phone), write a `note` of what you saw: the Sync page's status line,
  last synced time, last round time and requests.
- When you ask for help, point to `triplog/sync-logs/` (or the files you mean). The files contain
  your counts, dates and the repository name, but no key or token. Check one before you share it.
- Keep the directory until the conversion is done and a week of normal use has passed. Do not commit it to this branch.

### The evidence trail

Two records, so a changed or missing log can be noticed later, with no counts or money on GitHub:

1. **`triplog/sync-evidence/chain.log`** (tracked on this branch). `sync-log.sh` adds one line per step: time, file name,
   exit code, the file's SHA-256, and a chain hash covering the previous chain hash and every other field. It holds no
   counts, money or dates from your data. **Commit it at each gate** (after A1, after A2/B2, after S1, S3, and the end):
   `git add triplog/sync-evidence/chain.log && git commit -m "triplog: sync conversion evidence through S1"`. Once committed,
   a later edit to an old line shows in `git diff`.
2. **The logs themselves** are committed after every step to a **local-only branch**, `evidence/triplog-sync-logs`,
   checked out as a worktree in `triplog/sync-logs/`. The first run creates it and installs a `pre-push` hook that refuses
   any push of that branch (`git push --all` and `--mirror` included). The branch holds real counts and money: never push
   it, and never remove the hook. Look at it with `git log evidence/triplog-sync-logs`, or `git -C triplog/sync-logs log`.

`./sync-log.sh verify` recomputes everything: it reports a log that **changed**, a log that is **missing**, a log **not
chained**, and a **broken chain** (a chain line edited, removed or reordered). Run it before each gate and at the end, and
`note` the result. A changed or missing log can be restored from the local branch: `git -C triplog/sync-logs checkout -- .`.
Limits: this proves the logs were not altered after the fact on this machine; it does not prove a step was run honestly,
and someone who rewrites the whole chain *and* the local branch together would not be caught once neither is committed or
backed up. Committing `chain.log` at each gate is what makes that detectable.

## 0. Before touching anything

- [ ] The branch `triplog-sync` is reviewed and merged to `main` (open the PR from
      `https://github.com/mattscilipoti/deliverd/pull/new/triplog-sync`; the token is read-only, so you open it).
- [ ] Decide whether you accept the experimental, not-security-reviewed format for real trip data. If not, stop here.
- [ ] Nothing in the app is mid-shift: end any open shift on the phone and the TUI, or note it.
- [ ] The phone is charged, USB debugging works (`adb devices` lists it), and the host (not the container) has `~/triplog-backups/`.
- [ ] On the host, `triplog` is the release binary this repository builds: `command -v triplog`. If it finds nothing,
      link it once, from `triplog/`: `ln -s "$PWD/../dist/triplog-linux-amd64" ~/.local/bin/triplog` (a shell alias
      is not seen by `sync-log.sh`).

## 0.5 Rehearse on development data (DEV repository)

Nothing here touches real data: `triplog -dev` uses its own database and the `..._DEV` variables, and the phone's dev
app (**triplog (dev)**, red DEV line) is a separate app. `triplog/build.sh` and `triplog/phone/build.sh` (in the
container, on the branch being tried) build both; `phone/install.sh` (on the host) installs only the dev app.

- [ ] `triplog -dev -seed` (made-up shifts; it asks before replacing sessions already there), then
      `triplog -dev sync setup`, then `triplog -dev sync record save FILE`. Setup refuses a repository whose
      `triplog/devices/` already holds synced files: join that sync instead.
- [ ] Phone dev app: menu, Sync, join with the link from `triplog -dev sync link` and the DEV token. Both say Synced
      and show the same shifts.
- [ ] Log on the phone, see it in the TUI; edit in the TUI, see it on the phone. Turn the phone's network off, log,
      close the app, turn it on, open it: the entry arrives.
- [ ] With the TUI open: `triplog -dev sync status` works, and `triplog -dev sync now` is refused ("another triplog").
- [ ] **A link for another key asks first.** In **Join with a different link...** (phone) and `triplog -dev sync join -`
      (TUI), give the real link with a few characters of its `secret=` changed: each warns and offers a recovery record.
      **Cancel**, and check both still sync.
- [ ] Look: shift and entry lines end with 📱 or 💻 (phone: before 📍), the phone's lists say P, D, ... bus, ret, exp,
      and times are your local time.

## 1. Back up and record "before" numbers

TUI (real data), on the host, with the TUI closed:

- [ ] Find it: `triplog -prod -where` (normally `~/.config/deliverd/triplog/triplog.db`).
- [ ] Copy the database **and** its `-wal` and `-shm` files to `~/triplog-backups/tui-before/`
      (`cp ~/.config/deliverd/triplog/triplog.db* ~/triplog-backups/tui-before/`).
- [ ] **A1:** `./sync-log.sh A1-tui-check triplog -prod check`. **Run no other `triplog -prod ...` command before this one**: any command except `check` and `sync help` opens the database and upgrades it in place (the `opening` line of the report says whether it still would).
- [ ] `./sync-log.sh A1b-tui-backup-check triplog check ~/triplog-backups/tui-before/triplog.db` and confirm it matches A1 (the backup is good); `note` the result.

Phone (real app `triplog.phone`):

- [ ] Take a backup that includes the write-ahead files, not just `triplog.db` (a plain `cat files/triplog.db` can miss
      recent entries still in the `-wal` file):
      `adb exec-out "run-as triplog.phone sh -c 'cd files && tar cf - \$(ls | grep -E ^triplog.db)'" > ~/triplog-backups/phone-before.tar`
- [ ] Check the tar holds `triplog.db` (and `-wal`/`-shm` if present): `./sync-log.sh B0-phone-tar-list tar tf ~/triplog-backups/phone-before.tar`.
- [ ] Unpack it into its own directory, never into the app: `mkdir ~/triplog-backups/phone-before && tar xf ~/triplog-backups/phone-before.tar -C ~/triplog-backups/phone-before`.
- [ ] **B1:** `./sync-log.sh B1-phone-check triplog check ~/triplog-backups/phone-before/triplog.db`.
- [ ] Never run `check` on the live phone file; only on copies.

Do the two databases overlap?

- [ ] **C1:** `./sync-log.sh C1-overlap triplog check ~/triplog-backups/tui-before/triplog.db ~/triplog-backups/phone-before/triplog.db`.
      Read the "overlap" lines, and `note` which of the three cases you are in.
  - Both "in both" counts 0: the two hold different shifts; a merge just adds them. Continue.
  - Shifts or entries in both: they are copies of the same rows (same ids). The merge keeps one of each (the later
    write). That is fine; expect `merged: N live` to be what you see after syncing.
  - Same shifts under **different** ids (for example the same trip imported on one side and logged on the other):
    the merge cannot know they are the same and will show them twice. **Stop and tell me**, before syncing.
- [ ] `note` the "merged: N live" numbers (`./sync-log.sh note C1-expected "..."`). They are what both devices should have after the first full sync
      (give or take rows one side had deleted).

Also keep copies of anything that is not in the database: the scans folder under the data directory, and the
obdx data if you rely on it. Sync does not carry them.

## 2. Host environment and the production repository

- [ ] Create a **new private** GitHub repository for production data, separate from the DEV repository.
- [ ] Create a **fine-grained token** limited to that one repository: Contents = Read and write, nothing else, an
      expiry you will remember.
- [ ] Set the host variables (in the file you use for `remoteEnv`): `REPO_NAME_REPOSYNC_DATA_DELIVERD`
      (owner/name) and `REPO_TOKEN_REPOSYNC_DATA_DELIVERD` (the token). Also add the `…_TEST` pair that
      `check-dependencies.sh` expects, with a throwaway private repository and token
      (`REPO_NAME_REPOSYNC_DATA_TEST_EMPTY` is optional).
- [ ] Rebuild the container (Dev Containers: Rebuild Container), then run `.devcontainer/check-dependencies.sh` and
      confirm the `REPO_...` variables report as set (it prints names, never values) and the time zone is yours.
- [ ] The token is never pasted into a file, a command line or this chat. The TUI and the phone ask for it themselves.

## 3. Build from `main`

- [ ] `git checkout main && git pull`, then from the repository root `./build.sh` (builds the TUI release binary, scanin,
      and both phone apps). The production phone app is the default build. The tree is clean first (`git status`), so
      the version stamp carries no `-dirty`.
- [ ] Check the phone `.aar` is new: `./build.sh` rebuilds the Go core every time; do not call Gradle by hand.
- [ ] Run the tests once on `main`: Go (core, phone, tui, scanin) and the Kotlin unit tests.

## 3.5 Rehearse the upgrade on copies of your data

The new version upgrades a database in place when it opens it. Do that to copies first, made from the step 1 backups:

- [ ] `mkdir -p ~/triplog-backups/rehearsal/tui ~/triplog-backups/rehearsal/phone`, then
      `cp ~/triplog-backups/tui-before/triplog.db* ~/triplog-backups/rehearsal/tui/` and
      `cp ~/triplog-backups/phone-before/triplog.db* ~/triplog-backups/rehearsal/phone/`.
- [ ] Open each copy with the new build and quit (`q`):
      `triplog -prod -gigs off -db ~/triplog-backups/rehearsal/tui/triplog.db`, then the same with `rehearsal/phone/`.
      The phone's database has the same layout, so this shows the new tables and columns leave its data alone. It does not
      rewrite the phone's own node id (only the phone app does), so R2 keeps its `opening` line.
- [ ] `./sync-log.sh R1-tui-rehearsal triplog check ~/triplog-backups/rehearsal/tui/triplog.db` and
      `./sync-log.sh R2-phone-rehearsal triplog check ~/triplog-backups/rehearsal/phone/triplog.db`.
      **Gate: identical to A1 and B1** (shifts, entries, money, gigs, id codes). If not, stop and tell me.
- [ ] Show that the copies were really opened (an opened copy no longer hashes like its backup):
      `./sync-log.sh R3-rehearsal-hashes sha256sum ~/triplog-backups/tui-before/triplog.db ~/triplog-backups/rehearsal/tui/triplog.db ~/triplog-backups/phone-before/triplog.db ~/triplog-backups/rehearsal/phone/triplog.db`
- [ ] In each copy, look through History (`tab`) and open a few old sessions (`enter`): the times and entries look right.

## 4. Upgrade the TUI in place (no sync yet)

- [ ] Run the new release binary once (it migrates the schema and puts the program in front of its node id).
- [ ] **A2:** `./sync-log.sh A2-tui-check triplog -prod check`. Compare to A1 (`diff` the two log files below the header), then `note` the gate. **Gate: identical** shifts, entries, money, gigs and id codes.
      A difference means stop, restore `~/triplog-backups/tui-before/`, and tell me.
- [ ] Use it for a day if you like; it behaves as before.

## 5. Upgrade the phone in place (no sync yet)

- [ ] On the host, with the phone on USB: `phone/install.sh --prod --triplog`. Installing over the top keeps
      the data when the signing key is the same (the fixed debug key).
- [ ] **If it says the installed app has a different signing key** and offers to back up, uninstall and restore: this is
      the one risky path. If the phone already syncs it also deletes the sync key, so the script makes you confirm a recovery record or another synced device. Say yes only if it prints "backed up: triplog.db ..." with a non-zero size first. After it, confirm
      the restore line says "data restored". Keep the tar.
- [ ] Open the app: History shows the same shifts as before, and the version at the bottom of the screen has the date
      and commit you just built.
- [ ] Take a second backup tar like step 1 (`phone-after-upgrade.tar`), unpack it, and run **B2:** `./sync-log.sh B2-phone-check triplog check ~/triplog-backups/phone-after-upgrade/triplog.db`.
      **Gate: identical to B1** (shifts, entries, money, id codes). If it differs, stop and tell me; you still have
      `phone-before.tar`.

## 6. First sync: start on the device with the most data

Pick the device that holds more (from C1); call it the first device.

- [ ] On the first device, start sync:
  - TUI: `./sync-log.sh S1-setup triplog -prod sync setup` (the repository comes from `REPO_NAME_REPOSYNC_DATA_DELIVERD`;
    it asks first, then asks for the token with hidden input. Because its output is logged, it does not print the link;
    step 7 prints that on its own, in a terminal).
  - Phone: menu, Sync, "Set up": type the repository and token.
  It refuses a repository that already has data, so it cannot overwrite anything.
- [ ] Status says Synced and "Last synced" shows a time (`./sync-log.sh S1-status triplog -prod sync status`; on the phone, `note` the Sync page).
- [ ] **Save the recovery record outside this machine at once** (it holds the key; without it the repository files cannot be
      read). TUI: `triplog -prod sync record save FILE` (mode 0600; move it to a password manager or an offline
      place). Phone: Sync screen, save the record somewhere not on the phone.
- [ ] Check the repository on GitHub: one `.bin` file under the project's devices folder, unreadable text.
- [ ] Run `check` on the first device (label `S1-check`): **gate: unchanged** from its A2/B2 (sync never changes local rows by publishing).

## 7. Join the second device

On the TUI, close the screen before `sync join`, `now`, `setup`, `token` or `stop`: one program at a time may change
the sync settings. `status`, `link` and `record save` work while it is open. A device that already syncs with another
key warns and asks before a link replaces it: here that means something is wrong, so cancel and find out why.

- [ ] On the first device print the link (TUI: `triplog -prod sync link`; phone: "Show the link for another device").
      It carries the key: do not paste it anywhere shared, and keep it out of shell history (use `sync join -` on the
      second TUI and paste when prompted).
- [ ] On the second device: join with the link and its own token (TUI: `triplog -prod sync join -`; phone: Sync, join).
- [ ] The first round merges the other device's rows. Wait for Synced on both (`./sync-log.sh S2-join-status triplog -prod sync status` on the TUI; `note` the phone page).
- [ ] Run one more round on the first device (TUI: `./sync-log.sh S2-now triplog -prod sync now`; phone: Sync now) so it reads what the second
      published.
- [ ] **Gate: converged.** Copy the phone's database again (tar, unpack) as `phone-after-sync`, then
      `./sync-log.sh S3-tui-check triplog -prod check`, `./sync-log.sh S3-phone-check triplog check ~/triplog-backups/phone-after-sync/triplog.db`
      and `./sync-log.sh S3-overlap triplog check <the TUI database> ~/triplog-backups/phone-after-sync/triplog.db` (use the path
      from `triplog -prod -where`). Both should show the same
      shift and entry counts and **the same id codes**, equal to the "merged" numbers from C1 (give or take rows one side
      had deleted). `triplog check A B` should show 0 "only in the first/second".
- [ ] Spot check by eye: open the last week in History on both and compare a few shifts.
- [ ] The 📱 and 💻 icons end the lines of rows edited after the upgrade (older rows have none until edited: expected).

## 8. Watch it for a week

- [ ] Log a trip on the phone, see it on the TUI after a round; edit one on the TUI, see it on the phone.
- [ ] Delete one on one device and confirm it is gone on the other.
- [ ] Note the time of a round on the Sync page ("Last round"). Over about 10 s, or any failure code, tell me (the earlier
      30 s TUI round is still unexplained: open the sync page during the round and read which request it waits on).
- [ ] Keep every backup in `~/triplog-backups/` for at least a week, and delete none until two full days of normal use have
      passed.
- [ ] Put the token's expiry date in your calendar. When it expires the status says the token was rejected: update it on
      each device (TUI: `triplog -prod sync token`; the phone's Sync screen shows a new-token field).

## 9. If something goes wrong

- [ ] Stop syncing on the device that looks wrong: TUI `triplog -prod sync stop`, phone Sync, "Stop syncing". This
      keeps the local data and the device id.
- [ ] Restore that device from its before backup: phone `phone/install.sh --prod --restore` (puts the newest backup tar in
      `~/triplog-backups` back); TUI copy `tui-before/triplog.db*` back with the TUI closed.
- [ ] Re-run `check` and compare to A1 / B1.
- [ ] Delete the repository's files yourself on GitHub if you want a clean start; I will not do that for you.
- [ ] Tell me what `check` printed, the Sync page status code and detail, and which step you were on.

## Not covered by tests (worth watching in step 8)

Real GitHub rate limits, expiring tokens, mobile networks, a second phone, the phone's join screens, and two real
programs contending for the settings lock. The tests use a fake of GitHub.
