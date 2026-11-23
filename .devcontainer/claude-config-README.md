# Claude Code state for the deliverd devcontainer

This folder is bind-mounted into the devcontainer at `/home/vscode/.claude`.
It holds Claude Code's sign-in, chat history and memory for the deliverd project.

## Why it is here
Only the workspace folder is shared with the host, so without this mount Claude's
state would live in the container and be deleted on every rebuild. A plain host
folder cannot be lost to a rebuild, `docker volume prune`, or a changed
`devcontainerId`.

## Keep it private
It contains `.credentials.json`, a login token. Never commit it, never put it
inside a git repository, never share or upload it.

## Back up
Copy this folder (with Claude idle) to your backup location, e.g.
`cp -a ~/.claude-devcontainers/deliverd /path/to/backup/`.

## Reset / sign out
Close Claude, then delete this folder (`rm -rf ~/.claude-devcontainers/deliverd`).
The next devcontainer start recreates it empty and you sign in again.
