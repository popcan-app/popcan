# runtest

`Run(t, factory)` is the suite of `run.Runtime` (TEST-4). The fake passes it, the runtime over the apps' engine and the one of another machine have to. Each case asks for a `Bench` on a machine without apps; without `Advance` the case that needs a clock is skipped.

`NewFake(now)` is a runtime without an engine. `Break` makes a service unhealthy, `Away` the whole runtime unreachable, `Data` tells whether an app's folders are still there. Everything it starts is healthy at once.

Still to come with the real runtime: conditions between services, limits, folders with owners, crashes, dumps and what an app may reach.
