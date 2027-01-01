# runtest

`Run(t, factory)` is the suite of `run.Runtime` (TEST-4). The fake passes it, the runtime over the apps' engine and the one of another machine have to. Each case asks for a `Bench` on a machine without apps; without `Advance` the case that needs a clock is skipped.

`NewFake(now)` is a runtime without an engine. `Break` makes a service unhealthy, `Away` the whole runtime unreachable, `Data` tells whether an app's folders are still there. Everything it starts is healthy at once. The data of an app is one text (`Write`, `Text`) for `run.Copies`; `Beside` and `Sides` tell what jobs left, and `ShareBackups` gives two machines the same backups. `Programs` answers for what `Do` runs in an app, which has no program without it, and `Did` tells what was run.

`Disk` gives the machine of the fake a further disk, `Unplug` and `Plug` take it away and bring it back. A `Bench` with `Seat` and `Plug` runs the cases about disks; without them they are skipped.

Conditions between services, limits, folders with owners, crashes and what an app may reach are tried in `run/podman` with a real engine. Dumps are still to come.
