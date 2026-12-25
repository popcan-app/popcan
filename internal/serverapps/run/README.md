# run

The contract of what runs server apps on one machine (MOD-1): interfaces, types, errors and `Slot.Check`. The suite and a fake are `internal/serverapps/runtest`. `internal/serverapps/run/podman` is the implementation over the apps' engine. Nothing uses it yet.

## What an implementation must do

- It runs beside the engine it talks to. The server reaches the runtime of another machine through `internal/machines`.
- Every call can be made again after a crash and ends in the same state. `Prepare` keeps containers whose plan is the one it is given.
- `Placement` grows with every move of an app. The newest one that was ever here is kept on the machine, beside what should run, and outlives `Remove`. A lower one is `ErrPlacement`, so that a late call never hits data that came back. A higher one than what was prepared is `ErrNotFound` everywhere but in `Prepare`.
- `Prepare` starts nothing and stops nothing. An image that is not here is `ErrMissing`. `Slot.Check` is asked again, whatever the caller did.
- `Start` runs the plan prepared last, in the order of `Plan.Order` with the conditions of `Needs`. An app that runs an older plan is `ErrState` until it is stopped. With a trial it stops by itself; a `Start` without one confirms as `Confirm` does.
- `Remove` with data is `ErrState` while the app runs. Without data the folders stay for the next `Prepare`.
- `State` is a report: it holds apps nobody asked for as well.
- Secrets are in no error, state or log line. `Line.Text` is untrusted.
- Errors are those of this package; none of the engine's comes along.
