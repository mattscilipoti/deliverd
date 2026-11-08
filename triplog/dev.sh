#!/usr/bin/env bash
# Start the Expo dev server for the triplog app.
#
# Usage: triplog/dev.sh [expo start flags...]   e.g. --tunnel, --web, --lan
#
# The app reads EXPO_PUBLIC_API_URL and EXPO_PUBLIC_API_TOKEN, from the
# environment or triplog/mobile/.env. Metro listens on 8081, which the dev
# container forwards.
set -euo pipefail

app="$(cd "$(dirname "$0")" && pwd)/mobile"
cd "$app"

if [ ! -d node_modules ] || [ package-lock.json -nt node_modules ]; then
  npm install
fi

if [ ! -f .env ] && [ -z "${EXPO_PUBLIC_API_TOKEN:-}" ]; then
  echo "warning: EXPO_PUBLIC_API_TOKEN is not set; API calls will be rejected." >&2
  echo "         Put EXPO_PUBLIC_API_URL and EXPO_PUBLIC_API_TOKEN in $app/.env" >&2
fi

exec npx expo start "$@"
