# machines

The contract of the machines one Popcan runs on (MOD-1): `Machine`, and `Setting`, the key of the switch. The machine with the panel, the database and the Stash is a `Machine` as well, in its own process. `internal/machines/service` is the service.

- Code that talks to an engine runs beside that engine. `Phone` and `Apps` of another machine are the same interfaces over orders (`wire`), and what cannot be reached is `wire.ErrAway`, which is a `devices.ErrUnavailable`. An order that was sent goes on without the line.
- `Phone` implements every optional interface of `devices` that `internal/fleet` asks a provider for, and answers `ErrUnavailable` where the machine lacks one.
- `Dial` leads to exactly one `wire.End`. A public address is only for a machine whose owner lets others out through it.
- While `machines.enabled` is off no listener, key, table or container of all this exists.

`internal/machines/link` is the tunnel between them. `internal/machines/remote` is the phone's provider on another machine, and `Placed`, the one that asks whichever machine the phone is on. `internal/machines/copies` is the way of its backups. `internal/machines/machinetest` has two machines in one process.

## The service

`Service` is what the operations `machines-*`, `phone-place*`, `phone-delete` and `phone-logins*` answer with. While `machines.enabled` is off, or `Register` got no service, all of them are 409 with the code `off`.

- It opens nothing while the switch is off: no key, no row, no file, no port. A phone that is placed on another machine is `wire.ErrAway` then, and is never made here instead.
- A machine and its key are rows of `machines`. A removed one keeps its row, so its key never joins again, and its address stays taken for a while (`MachineAddressesTaken`).
- The machine Popcan runs on has a row too, named by `machine_self` with the id of the main key in Stash. The API always names it by its id; in the rows of the phone and of apps it is the empty string, so that they need no change when Popcan itself moves.
- A code is a row with the public half of its temporary key and its address, which is all `wire.Desk` needs. The code itself is shown once and kept nowhere. `MachineCodeUse` and `MachineAdd` go into one transaction.
- `MachineSaid` keeps the networks a machine told last when the new ones are not known.
- `PhonePlace` places a phone that has no data yet, and raises its placement. A phone with data goes elsewhere by `PhoneMover` alone (`phone-move*`, `internal/fleet/move.go`). `PhoneGround` is what it needs of the service.
- `phone_fills` has the logins a phone on another machine asked for. A yes lasts for that machine, login and app or site.
- What a move of the phone left on a machine does not keep it: `Remove` deletes it. A phone on it that nobody here knows of does.
- `Remove` is `ErrUsed` while a `Use` of the kind phone or app is there, unless the machine is lost.

- The term is a file beside the database and in no backup: a restored copy elsewhere makes a higher one and is the main machine from then on. The old one hears of it from the machines, believes it only with a proof by the main key, tells the owner once and orders nothing more by itself.
- `Fit` is what speaks against the phone on a machine.
- A machine is away after 30 seconds. The owner is told once after 10 minutes, and once when it is back.
- The machines follow the version of this one by themselves, one at a time. A server whose image was built here has no digest to name, so it updates nobody.

## The main machine

- `MainMover` (`main-move*`, `internal/machines/handover`) moves Popcan itself while both servers run; `MainTaker` (`main-taking*`, `internal/machines/service/taking.go`) takes over the machines of a lost server after a restore. Neither begins without the owner. `MainTaker` is **not built yet** and answers `not-built`. While Popcan moves nothing else begins (`MainBusy`).
- Which machine is the main one is a file on each of them ([role](role/README.md)). `main-aside` says it to anybody, also on a server that stands still.
- `ErrMainMoves` is for whatever would begin while Popcan moves, `ErrTaking` for what needs the machines before the owner took them over.

## Logins

`Open`, `May`, `Sent` and `Filled` are the rule `internal/autofill` asks before a login goes to a phone elsewhere. The first time the owner is asked, and the login does not go; after a yes it does, for that machine, login and app or site. A no holds for an hour. More than 5 different logins wanted within an hour stop all of them until the owner says otherwise.

## The parts around it

- `Lines` is what the network needs: where the phone is and which networks it must be kept from there, the machines that are exits, a connection through one of them, and the connections of the phone's sidecar from another machine.
- `Users` is asked by the service what of a part stands on a machine or needs it.

## Rights

`server.read` lists machines and shows one, without the address it joined from and without the words of its checks. Everything else is the owner's session's; a code, an exit, a removal, the place of the phone and letting logins go on need a recent sign-in, as do a move of Popcan, its way back, the end of that way, and all that is said about the servers of a lost one. `main-aside` is open to anybody. `machines-hello` is open to anybody while a code is.
