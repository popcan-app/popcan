# machines

The contract of the machines one Popcan runs on (MOD-1): `Machine`, and `Setting`, the key of the switch. The machine with the panel, the database and the Stash is a `Machine` as well, in its own process. Nothing uses it yet.

- Code that talks to an engine runs beside that engine. `Phone` and `Apps` of another machine are the same interfaces over orders (`wire`), and what cannot be reached is `wire.ErrAway`, which is a `devices.ErrUnavailable`. An order that was sent goes on without the line.
- `Phone` implements every optional interface of `devices` that `internal/fleet` asks a provider for, and answers `ErrUnavailable` where the machine lacks one.
- `Dial` leads to exactly one `wire.End`. A public address is only for a machine whose owner lets others out through it.
- While `machines.enabled` is off no listener, key, table or container of all this exists.

`internal/machines/link` is the tunnel between them. `internal/machines/remote` is the phone's provider on another machine, and `Placed`, the one that asks whichever machine the phone is on. `internal/machines/machinetest` has two machines in one process.
