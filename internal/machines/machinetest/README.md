# machinetest

A main machine and its helpers in one process, for tests: real WireGuard and TCP over a network in memory. No socket, no port, no root.

- `New(t)` is a `World`: `Main`, and `Helper` that has joined it. `Side.Dial` and `Side.Listen` are its end of the tunnel (`wire.Net`), `Allow` replaces the peers of a main machine, `Connect` sends a helper to one. More machines, or a second main one, come from `Net.Up`.
- Faults: `Net.Cut` takes a machine off the network, `Net.Lose` drops a share of the packets, `Net.Delay` holds them back in their order, `Net.Rate` makes the line narrow with a queue of 100 ms, `Net.Move` gives a machine another address, `Side.Down` ends a machine, `Side.Restart` begins it again with the same key. An answer that is lost after the work was done: cut the machine in the handler, after the work.
- `Net.Bind` is a `conn.Bind`, so another end of the tunnel can stand on the same network.
- `NewDesk` is a `wire.Desk` in memory, with codes, joining and removal.
- `NewService` is a `machines.Service` in memory, with the main machine and the phone on it; `Joins` lets a machine join with a code, `Set`, `SetUses`, `SetMade` and `SetLogins` change what it answers. `NewLines` is a `machines.Lines`: `SetSite` and `SetExits` say where everything is, `Public` is the internet, `Sidecar` connects as the phone's sidecar does.
- `NewMover` is a `machines.PhoneMover` in memory; `End` says how the move ended, and one that is done leaves a way back.
- `NewMainMover` and `NewMainTaker` are a `machines.MainMover` and a `machines.MainTaker` in memory; `Reach` and `End` say how far the move is, `Find` puts a server with what lies on it there to take over.
- `Clock` moves only when it is told to, for code that is given a clock. WireGuard and TCP keep the real one, because their timers cannot be given another. WireGuard tries a lost handshake again after 5 s and drops keys it lost only after 15 s or more; after `Main.Restart` a helper that dials waits that long.
- `whole_test.go` joins the real link, helper and phone provider over this network: a machine joins, its phone is used, and the line or either machine ends in the middle of an order.
- `ways_test.go` puts the real data plane of the phone's sidecar, the server's ways out and `internal/netapply` on top: a VPN and an exit chosen by rules for a phone on another machine, names, the guard, and that nothing goes out directly while the line, the exit or the main machine is away. The kernel's part, which steers an app into the sidecar, is not in it.
- Losses are drawn from a fixed seed, but the order of packets is that of the goroutines, so a test must not count on which one is lost.
- Every stack has a worker for each processor Go may use, and they are slow under the race detector: with 12 processors a test takes three to six times as long as with 2. A package with many of these tests sets `runtime.GOMAXPROCS(2)` in its `TestMain`.
