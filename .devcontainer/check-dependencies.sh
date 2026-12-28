#!/usr/bin/env bash
set -euo pipefail

# Smoke check after a rebuild: prints each tool's version and fails if one is
# missing. Started from devcontainer-kit's go,web reference; the tools below the
# kit's own list are this project's (postCreateCommand and install-android.sh).

show_version() {
  printf '==> %-28s' "$1"
  shift
  "$@" 2>&1 | sed -n '1p'
}

show_present() {
  printf '==> %-28s' "$1"
  command -v "$1"
}

# From the kit's go,web stacks.
show_version 'go' go version
show_version 'node' node --version
show_version 'npm' npm --version
show_version 'git' git --version
show_version 'jq' jq --version

# Specific to deliverd.
show_version 'gh' gh --version
show_version 'java' java -version
show_version 'python3' python3 --version
show_version 'gopls' gopls version
show_version 'dlv' dlv version
show_version 'govulncheck' govulncheck -version
show_version 'actionlint' actionlint -version
# gomobile and sdkmanager print warnings on their first version line, so check presence.
show_present 'gomobile'
show_present 'gobind'
# A failed test to the left of && does not stop a script under set -e, so each of these says MISSING and exits itself.
sdkmanager="${ANDROID_HOME:-}/cmdline-tools/latest/bin/sdkmanager"
printf '==> %-28s' 'sdkmanager'
if [ -x "$sdkmanager" ]; then echo "$sdkmanager"; else echo "MISSING ($sdkmanager)"; exit 1; fi
printf '==> %-28s' 'Android NDK'
if [ -d "${ANDROID_NDK_HOME:-}" ]; then echo "$ANDROID_NDK_HOME"; else echo "MISSING (ANDROID_NDK_HOME=${ANDROID_NDK_HOME:-unset})"; exit 1; fi

# Sync repositories and tokens (remoteEnv in devcontainer.json, taken from the host's environment). All are required:
# DEV for development (go run, hand tests), TEST for automated tests that need a real repository, DELIVERD for
# production. Only the names are checked and printed, never the values. All missing names are listed before it fails.
printf '\n'
missing=()
for env in DEV TEST DELIVERD; do
  for kind in NAME TOKEN; do
    var="REPO_${kind}_REPOSYNC_DATA_${env}"
    printf '==> %-44s' "$var"
    if [ -n "${!var:-}" ]; then echo "set"; else echo "MISSING (unset or empty on the host)"; missing+=("$var"); fi
  done
done
# Optional: the repository tests that need an EMPTY repository. Only a warning, never a failure.
printf '==> %-44s' 'REPO_NAME_REPOSYNC_DATA_TEST_EMPTY'
if [ -n "${REPO_NAME_REPOSYNC_DATA_TEST_EMPTY:-}" ]; then echo "set"; else echo "WARNING: not set (optional: tests that need an empty repository will be skipped)"; fi
printf '==> %-44s' 'time zone (TZ)'
if [ -n "${TZ:-}" ] && [ -f "/usr/share/zoneinfo/$TZ" ]; then echo "$TZ"; else echo "WARNING: TZ is unset or unknown (${TZ:-unset}): the programs show UTC"; fi
if [ "${#missing[@]}" -gt 0 ]; then
  printf '\nMissing: %s\nSet them in the host environment, then rebuild the container.\n' "${missing[*]}"
  exit 1
fi

printf '\nAll dependency checks passed.\n'
