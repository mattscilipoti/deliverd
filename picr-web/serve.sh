#!/usr/bin/env bash
# Serve picr-web on http://localhost:8080 (or the port given). Any static server works; there is no build.
cd "$(dirname "$0")" && exec python3 -m http.server "${1:-8080}" --bind 0.0.0.0
