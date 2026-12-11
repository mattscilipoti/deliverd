# GitHub token for `gh` in the devcontainer

`gh` (installed by the devcontainer) signs in with the environment variable `GH_TOKEN`, which comes from the **host's** variable
`GH_TOKEN_DELIVERD`. The token is read-only and limited to this repository, so Claude (and anything else running in the container) can
read pull requests, review comments, issues and CI results, and cannot push, merge or change anything.

## Make the token (once)
1. On GitHub: your avatar, Settings, Developer settings, Personal access tokens, **Fine-grained tokens**, Generate new token.
2. Token name `deliverd devcontainer (read-only)`. Expiration: 90 days (it is a read-only token; renew it when it lapses).
3. Resource owner: your account. **Repository access: Only select repositories** and choose `mattscilipoti/deliverd`.
4. Repository permissions, all **Read-only**: Contents, Pull requests, Issues, Actions, Metadata (Metadata is added for you). Add "Commit
   statuses" too if the list has it. There is no "Checks" permission for this kind of token, and none is needed: review comments come with
   Pull requests, and the results of GitHub Actions runs with Actions. Leave every other permission at "No access".
5. Generate token and copy it now (GitHub shows it once).

## Give it to the container
6. On the host, put it in your shell profile (`~/.profile`, or `~/.zshrc`), not in the repo:
   `export GH_TOKEN_DELIVERD=github_pat_...`
   Log out and in again (or restart the shell that starts VS Code), so VS Code sees the variable. Start VS Code from that shell
   if it was already open.
7. Rebuild the container: Command Palette, "Dev Containers: Rebuild Container". The rebuild installs `gh` and passes the token in.

## Check it
In the container: `gh auth status` says it is logged in with `GH_TOKEN`, and `gh pr view 1 --repo mattscilipoti/deliverd --comments` prints
the pull request with its review comments. `gh pr merge` or `git push` through `gh` must fail for lack of permission: that is the
token doing its job.

## Take it away
Delete the token on GitHub (Settings, Developer settings, Fine-grained tokens, Revoke) and remove the line from your profile. Nothing in
the repo holds it.
