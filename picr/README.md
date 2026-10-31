# picr

A terminal tool for picking between delivery routes. Enter each candidate and it ranks them by pay per hour, per mile, per delivery or total, and flags the ones that are tight, heavy or have several pickups.

## Run

```
go run .                 # from the picr directory
go run . -file ./my.json # use a different route list
```

Routes are saved as you add, edit and delete them, in `~/.config/picr/routes.json`.

## Entering a route

| Field | Notes |
|---|---|
| Pay | USD: `45`, `$45.50` |
| Miles | decimal |
| Time | `1h:30m`, `1h30m`, `1:30`, `90m` or `45` (minutes) |
| Deliveries | whole number, 1 or more |
| Fit | optional: `easy` or `tight` |
| Multi-pickup | optional: `y` or `n` |
| Start, End | optional; used as the route's name |
| Heaviest lb | optional; flagged as heavy from 50 lb |

Pay, miles, time and deliveries are required. Tab moves between fields; Enter moves on, and adds the route once you are past Deliveries.

## Keys

`Esc` switches to command mode: `↑↓` select, `e` edit, `d` delete, `s` change what routes are ranked by, `c` clear all, `a` back to the form, `?` help, `q` quit.

## Notes

- The ranking uses only the numbers. Fit, pickups and weight are shown beside each route, not scored, so a high-paying tight route still ranks first; read the notes column.
- Weight is in pounds, as in deliverd.
