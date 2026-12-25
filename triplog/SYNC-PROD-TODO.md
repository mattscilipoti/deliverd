# Converting production triplog to GitHub sync: checklist

Goal: the real phone app (`triplog.phone`) and the real TUI (real data) sync through one private repository, with
**no trip data lost or duplicated**. Nothing here has been run against real data. Tick a box only when you have seen
the result. The sync format is **experimental and not independently security-reviewed**: your logs hold places and
odometer readings.

`triplog check` prints what a database holds (see `tui/README.md`, "Check a database"). It opens the file read-only
and never creates or changes anything. It is how every "same as before" gate below is decided.

Writing the numbers down: keep a file `~/triplog-backups/sync-numbers.txt` and paste each `check` output into it,
labelled (A1, A2, ...). Gates compare these.

## 0. Before touching anything

- [ ] The branch `triplog-sync` is reviewed and merged to `main` (open the PR from
      `https://github.com/mattscilipoti/deliverd/pull/new/triplog-sync`; the token is read-only, so you open it).
- [ ] Decide whether you accept the experimental, not-security-reviewed format for real trip data. If not, stop here.
- [ ] Nothing in the app is mid-shift: end any open shift on the phone and the TUI, or note it.
- [ ] The phone is charged, USB debugging works (`adb devices` lists it), and the host has `~/triplog-backups/`.

## 1. Back up and record "before" numbers

TUI (real data), on the host, with the TUI closed:

- [ ] Find it: `triplog -prod -where` (normally `~/.config/deliverd/triplog/triplog.db`).
- [ ] Copy the database **and** its `-wal` and `-shm` files to `~/triplog-backups/tui-before/`
      (`cp ~/.config/deliverd/triplog/triplog.db* ~/triplog-backups/tui-before/`).
- [ ] **A1:** `triplog -prod check` and paste the output into the numbers file.
- [ ] Also run `triplog check ~/triplog-backups/tui-before/triplog.db` and confirm it matches A1 (the backup is good).

Phone (real app `triplog.phone`):

- [ ] Take a backup that includes the write-ahead files, not just `triplog.db` (a plain `cat files/triplog.db` can miss
      recent entries still in the `-wal` file):
      `adb exec-out "run-as triplog.phone sh -c 'cd files && tar cf - \$(ls | grep -E ^triplog.db)'" > ~/triplog-backups/phone-before.tar`
- [ ] Check the tar holds `triplog.db` (and `-wal`/`-shm` if present): `tar tf ~/triplog-backups/phone-before.tar`.
- [ ] Unpack it into its own directory, never into the app: `mkdir ~/triplog-backups/phone-before && tar xf ~/triplog-backups/phone-before.tar -C ~/triplog-backups/phone-before`.
- [ ] **B1:** `triplog check ~/triplog-backups/phone-before/triplog.db`; paste it into the numbers file.
- [ ] Never run `check` on the live phone file; only on copies.

Do the two databases overlap?

- [ ] **C1:** `triplog check ~/triplog-backups/tui-before/triplog.db ~/triplog-backups/phone-before/triplog.db`. Read the
      "overlap" lines.
  - Both "in both" counts 0: the two hold different shifts; a merge just adds them. Continue.
  - Shifts or entries in both: they are copies of the same rows (same ids). The merge keeps one of each (the later
    write). That is fine; expect `merged: N live` to be what you see after syncing.
  - Same shifts under **different** ids (for example the same trip imported on one side and logged on the other):
    the merge cannot know they are the same and will show them twice. **Stop and tell me**, before syncing.
- [ ] Write down the "merged: N live" numbers. They are what both devices should have after the first full sync
      (give or take rows one side had deleted).

Also keep copies of anything that is not in the database: the scans folder under the data directory, and the
obdx data if you rely on it. Sync does not carry them.

## 2. Host environment and the production repository

- [ ] Create a **new private** GitHub repository for production data, separate from the DEV repository.
- [ ] Create a **fine-grained token** limited to that one repository: Contents = Read and write, nothing else, an
      expiry you will remember.
- [ ] Set the host variables (in the file you use for `remoteEnv`): `REPO_NAME_REPOSYNC_DATA_DELIVERD`
      (owner/name) and `REPO_TOKEN_REPOSYNC_DATA_DELIVERD` (the token). Also add the `…_TEST` pair that
      `check-dependencies.sh` expects, with a throwaway private repository and token.
- [ ] Rebuild the container (Dev Containers: Rebuild Container), then run `.devcontainer/check-dependencies.sh` and
      confirm all six variables report as set (it prints names, never values).
- [ ] The token is never pasted into a file, a command line or this chat. The TUI and the phone ask for it themselves.

## 3. Build from `main`

- [ ] `git checkout main && git pull`, then from the repository root `./build.sh` (builds the TUI release binary, scanin,
      and both phone apps). The production phone app is the default build.
- [ ] Check the phone `.aar` is new: `./build.sh` rebuilds the Go core every time; do not call Gradle by hand.
- [ ] Run the tests once on `main`: Go (core, phone, tui, scanin) and the Kotlin unit tests.

## 4. Upgrade the TUI in place (no sync yet)

- [ ] Run the new release binary once (it migrates the schema and puts the program in front of its node id).
- [ ] **A2:** `triplog -prod check`. Compare to A1. **Gate: identical** shifts, entries, money, gigs and id codes.
      A difference means stop, restore `~/triplog-backups/tui-before/`, and tell me.
- [ ] Use it for a day if you like; it behaves as before.

## 5. Upgrade the phone in place (no sync yet)

- [ ] On the host, with the phone on USB: `triplog/phone/install.sh --prod --triplog`. Installing over the top keeps
      the data when the signing key is the same (the fixed debug key).
- [ ] **If it says the installed app has a different signing key** and offers to back up, uninstall and restore: this is
      the one risky path. Say yes only if it prints "backed up: triplog.db ..." with a non-zero size first. After it, confirm
      the restore line says "data restored". Keep the tar.
- [ ] Open the app: History shows the same shifts as before.
- [ ] Take a second backup tar like step 1 (`phone-after-upgrade.tar`), unpack it, and run **B2:** `triplog check` on it.
      **Gate: identical to B1** (shifts, entries, money, id codes). If it differs, stop and tell me; you still have
      `phone-before.tar`.

## 6. First sync: start on the device with the most data

Pick the device that holds more (from C1); call it the first device.

- [ ] On the first device, start sync:
  - TUI: `triplog -prod sync setup` (the repository comes from `REPO_NAME_REPOSYNC_DATA_DELIVERD`; it asks first,
    then asks for the token with hidden input).
  - Phone: menu, Sync, "Set up": type the repository and token.
  It refuses a repository that already has data, so it cannot overwrite anything.
- [ ] Status says Synced and "Last synced" shows a time.
- [ ] **Save the recovery record outside this machine at once** (it holds the key; without it the repository files cannot be
      read). TUI: `triplog -prod sync record save FILE` (mode 0600; move it to a password manager or an offline
      place). Phone: Sync screen, save the record somewhere not on the phone.
- [ ] Check the repository on GitHub: one `.bin` file under the project's devices folder, unreadable text.
- [ ] Run `check` on the first device: **gate: unchanged** from its A2/B2 (sync never changes local rows by publishing).

## 7. Join the second device

- [ ] On the first device print the link (TUI: `triplog -prod sync link`; phone: "Show the link for another device").
      It carries the key: do not paste it anywhere shared, and keep it out of shell history (use `sync join -` on the
      second TUI and paste when prompted).
- [ ] On the second device: join with the link and its own token (TUI: `triplog -prod sync join -`; phone: Sync, join).
- [ ] The first round merges the other device's rows. Wait for Synced on both.
- [ ] Run one more round on the first device (TUI: `triplog -prod sync now`; phone: Sync now) so it reads what the second
      published.
- [ ] **Gate: converged.** Copy the phone's database again (tar, unpack) as `phone-after-sync`, then
      `triplog -prod check` and `triplog check ~/triplog-backups/phone-after-sync/triplog.db`. Both should show the same
      shift and entry counts and **the same id codes**, equal to the "merged" numbers from C1 (give or take rows one side
      had deleted). `triplog check A B` should show 0 "only in the first/second".
- [ ] Spot check by eye: open the last week in History on both and compare a few shifts.
- [ ] The 📱 and 💻 icons show on rows edited after the upgrade (older rows are blank until edited: expected).

## 8. Watch it for a week

- [ ] Log a trip on the phone, see it on the TUI after a round; edit one on the TUI, see it on the phone.
- [ ] Delete one on one device and confirm it is gone on the other.
- [ ] Note the time of a round on the Sync page ("Last round"). Over about 10 s, or any failure code, tell me (the earlier
      30 s TUI round is still unexplained: open the sync page during the round and read which request it waits on).
- [ ] Keep every backup in `~/triplog-backups/` for at least a week, and delete none until two full days of normal use have
      passed.
- [ ] Put the token's expiry date in your calendar. When it expires the status says the token was rejected: update it on
      each device (the TUI asks; the phone has an "update token" field).

## 9. If something goes wrong

- [ ] Stop syncing on the device that looks wrong: TUI `triplog -prod sync stop`, phone Sync, "Stop syncing". This
      keeps the local data and the device id.
- [ ] Restore that device from its before backup: phone `./install.sh --prod --restore` (puts the newest backup tar in
      `~/triplog-backups` back); TUI copy `tui-before/triplog.db*` back with the TUI closed.
- [ ] Re-run `check` and compare to A1 / B1.
- [ ] Delete the repository's files yourself on GitHub if you want a clean start; I will not do that for you.
- [ ] Tell me what `check` printed, the Sync page status code and detail, and which step you were on.

## Not covered by tests (worth watching in step 8)

Real GitHub rate limits, expiring tokens, mobile networks, and a second phone. The tests use a fake of GitHub.
