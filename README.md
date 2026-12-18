# deliverd

Tools for delivery driving in a 2013 Toyota Prius v. Each app is its own Go module (or project) in its own folder; `build.sh` in each folder puts a static Linux binary in `dist/`. Run `./build.sh` here to build every app whose source changed since its last build (`-n` shows what would be built, `-f` rebuilds all, `arm64` changes the target, `--no-android` leaves out the phone apps, which take minutes to build and are skipped on a machine without the JDK and Android SDK; the last line then says they were not checked).

| Folder | App | What it does |
|---|---|---|
| [loadcheck/](loadcheck/README.md) | `loadcheck` | Checks whether a load fits in the car by size, volume and weight, with a 3D packing layout |
| [picr/](picr/README.md) | `picr` | Ranks delivery routes |
| [picr-web/](picr-web/README.md) | picr-web | Local-first web port of picr |
| [triplog/](triplog) | `triplog`, `scanin` | Delivery trip log and scan review |
| [tools/obdx/](tools/obdx/README.md) | `obdx`, `coolmon` | OBD-II data recorder and monitors |

Saved data for the apps lives under `~/.config/deliverd/` (loadcheck's saved loads keep the `deliverd` folder name from before the rename).
