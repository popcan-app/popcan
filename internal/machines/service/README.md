# service

The machines of one Popcan on the main one (MOD-1): `machines.Service` for the panel, `machines.Lines` for the network of the phone, `wire.Desk` for the tunnel, `Place` for `remote.NewPlaced`, and `Open`, `May` and `Filled` for `internal/autofill`.

## What it needs

`Options` has everything: the database, a `secrets.Store` for the main key, a folder for the term, the phone's provider on this machine, and functions for the switch, names, addresses, the Inbox and questions to the owner. `Run` keeps the tunnel open while the switch is on and looks after the machines; `Kick` is for a change of the switch or the addresses. `Exit` opens a public address from a machine, and without it there are no exits.

## Guarantees

- While the switch is off there is no key, row, file or port. The first use of it makes them.
- A phone is made only where it is placed at that moment, and its place does not change while one is made.
- A code is used up in the same transaction that takes a machine in. The same machine gets the same answer again until the code runs out; a removed one is never let in again.
- Another main machine is believed only with a proof by the main key (`wire.Term`).
- The machine of the phone reaches `wire.PortEgress`, and nobody reaches another port but the one for orders.
- What a machine said last is kept in its row and shown while it is away, and the networks around it stay known.

## Clocks

`Options.Now` is the clock of codes, notices and rows. Whether a machine is away is measured on the real one, as the tunnel does.

## Not proven

Two real servers, a proxy before the panel, and an update of a machine that runs in a container.
