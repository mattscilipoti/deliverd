# common

Code the deliverd apps share. One Go module, `deliverd/common`; apps use it with `replace deliverd/common => ../common`.

## vehicle

The one description of the cars. Every app that needs a vehicle reads the same file:

| Data | File |
|---|---|
| Real | `~/.config/deliverd/vehicles.json` |
| Development (`go run`, `-dev`) | `common/devdata/vehicles.json` (gitignored) |

Each vehicle has an `id`, a `short` name, the year, make and model, a `powertrain` (`gas`, `hybrid`, `plug-in` or blank), a seats-up and a seats-down cargo box (length x width x height, inches), listed volumes (ft³, with `listedNote` for their source), the payload and its source, the driver's weight, mpg, EPA mpg, wear per mile and fuel grade. `hlc` and `deleted` are there for a later sync; nothing stamps the `hlc` yet.

- **picr** edits the vehicles (Vehicles screen) and uses the seats-down box for its fit alerts. A picr that finds no shared file imports its old `<picr dir>/.vehicles.json` once and leaves it in place. With `-dir`, picr keeps its vehicles in that directory instead.
- **loadcheck** reads them: the active vehicle first, then the others that have a box.
- Not yet on it: triplog (`Session.Vehicle` is free text), obdx/coolmon, picr-web.

The Prius v's numbers (payload 915 lb, 175 lb driver, 89x42x31 in seats down, 38x42x31 in seats up, mpg 41, wear 0.18) are in `vehicle.Default()` only.
