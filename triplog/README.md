# triplog

Logs delivery sessions (pickups, deliveries, breaks, gas) and computes pay, expenses, miles and rates.

- `api/`: Go HTTP API backed by Postgres (Neon).
- `mobile/`: Expo app. It is local-first: every action is saved on the phone first, queued, and
  replayed to the API when there is a connection. Writes are idempotent on their ids, so retries are safe.
- `tui/`: Go terminal app. It is local-first with its own SQLite database and does not use the API (see `tui/README.md`).
- `dev.sh` starts the Expo dev server; `api.sh` runs the API.

## Set up Neon

1. Sign up at <https://neon.tech> (the free plan is enough) and create a project. Pick the region
   closest to where the API will run. Keep the default Postgres version and database (`neondb`).
2. Open the project's **Connect** dialog. Turn **Connection pooling off** so the string is the direct one
   (the host has no `-pooler`). The API uses pgx prepared statements, which Neon's pooled endpoint
   doesn't support.
3. Copy the connection string. It looks like
   `postgresql://USER:PASSWORD@ep-xxxx.REGION.aws.neon.tech/neondb?sslmode=require`.
4. `cp triplog/api/.env.example triplog/api/.env` and set `DATABASE_URL` to that string. Set `API_TOKEN` to
   `openssl rand -hex 32`.
5. `triplog/api.sh`. On start the API applies `api/migrations/*.sql`, so there is no schema to create by hand.
   You should see `listening on :8080`. Check `curl localhost:8080/healthz` (prints `ok`).
6. Optional: in the Neon console's **SQL Editor** run `select * from sessions;` to confirm the tables exist.

Neon suspends idle databases, so the first request after a pause takes a second or two. The app's queue
absorbs that.

## Point the app at the API

1. `cp triplog/mobile/.env.example triplog/mobile/.env`. Set `EXPO_PUBLIC_API_TOKEN` to the same value as `API_TOKEN`.
2. `EXPO_PUBLIC_API_URL` must be reachable from the phone, so `localhost` won't work. Either:
   - deploy the API somewhere with HTTPS (Fly.io, Render, Cloud Run; it only needs `DATABASE_URL`,
     `API_TOKEN` and `PORT`), or
   - while developing, forward port 8080 in VS Code (Ports tab, visibility Public) and use that URL.
3. `triplog/dev.sh`, then open the QR code in Expo Go. Use `--tunnel` if the phone can't reach the dev container.

`EXPO_PUBLIC_*` values are bundled into the app, so the token is not secret from anyone who has the
app. It is fine for personal use.
