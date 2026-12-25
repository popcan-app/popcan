# machines

The contract of the machines one Popcan runs on (MOD-1): `Machine`, and `Setting`, the key of the switch. The machine with the panel, the database and the Stash is a `Machine` as well, in its own process. The service is still to come.

- Code that talks to an engine runs beside that engine. `Phone` and `Apps` of another machine are the same interfaces over orders (`wire`), and what cannot be reached is `wire.ErrAway`, which is a `devices.ErrUnavailable`. An order that was sent goes on without the line.
- `Phone` implements every optional interface of `devices` that `internal/fleet` asks a provider for, and answers `ErrUnavailable` where the machine lacks one.
- `Dial` leads to exactly one `wire.End`. A public address is only for a machine whose owner lets others out through it.
- While `machines.enabled` is off no listener, key, table or container of all this exists.

`internal/machines/link` is the tunnel between them. `internal/machines/remote` is the phone's provider on another machine, and `Placed`, the one that asks whichever machine the phone is on. `internal/machines/machinetest` has two machines in one process.

## The service

`Service` is what the operations `machines-*`, `phone-place*` and `phone-logins*` answer with. While `machines.enabled` is off, or `Register` got no service, all of them are 409 with the code `off`.

- A machine and its key are rows of `machines`. A removed one keeps its row, so its key never joins again, and its address stays taken for a while (`MachineAddressesTaken`).
- The machine Popcan runs on has a row too, named by `machine_self` with the id of the main key in Stash. The API always names it by its id; in the rows of the phone and of apps it is the empty string, so that they need no change when Popcan itself moves.
- A code is a row with the public half of its temporary key and its address, which is all `wire.Desk` needs. The code itself is shown once and kept nowhere. `MachineCodeUse` and `MachineAdd` go into one transaction.
- `MachineSaid` keeps the networks a machine told last when the new ones are not known.
- `PhonePlace` places a phone that has no data yet, and raises its placement. Nothing moves a phone.
- `phone_fills` has the logins a phone on another machine asked for. A yes lasts for that machine, login and app or site.
- `Remove` is `ErrUsed` while a `Use` of the kind phone or app is there, unless the machine is lost.

## The parts around it

- `Lines` is what the network needs: where the phone is and which networks it must be kept from there, the machines that are exits, a connection through one of them, and the connections of the phone's sidecar from another machine.
- `Users` is asked by the service what of a part stands on a machine or needs it.

## Rights

`server.read` lists machines and shows one, without the address it joined from and without the words of its checks. Everything else is the owner's session's; a code, an exit, a removal, the place of the phone and letting logins go on need a recent sign-in. `machines-hello` is open to anybody while a code is.
