#!/usr/bin/env bash
# Run the triplog API against the database in triplog/api/.env.
set -euo pipefail

api="$(cd "$(dirname "$0")" && pwd)/api"
cd "$api"

if [ ! -f .env ]; then
  echo "missing $api/.env; copy .env.example and fill it in (see triplog/README.md)" >&2
  exit 1
fi

set -a
. ./.env
set +a
exec go run . "$@"
