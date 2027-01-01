# machines/remote

Another machine as the main one sees it (MOD-1). Nothing uses it yet.

- `Provider` is `devices.Full` over `internal/machines/wire`: one order or question per method, each with the term, the placement of the phone and `PhoneSettings` (the image and the certificate, never its key). It needs one end of the tunnel (`wire.Net`) and the machine's address in it.
- `Placed` hands each call to the provider of the machine the phone is on at that moment. `Placed.Free` is the free space of that machine's disk, for `fleet.Options.Free`. `Events` follow a phone that moved within 10 seconds.
- The volumes it names (`Volume`) are no engine's: only [copies](../copies/README.md) can use them. `DataVolume` is empty, so the fleet makes a copy there and the phone is off only for that.
- `Connect` leads to the phone's sidecar and nowhere else. The answer's own `Endpoint` is dropped.

## Orders

- An order is sent under one id until it is answered, and asked for until it ended. The machine does it once, whether or not the line holds. Without an answer for 30 seconds it is `wire.ErrAway`; a machine that is away is asked at most every 5 seconds, everybody else is told at once.
- `wire.ErrUnknown` is an order whose end is not known: the machine was cut off, forgot it, answered something that cannot be, refused it after it may have arrived, or the caller's context ended first (then it is that error too). Orders that end in the same state however often they are given are repeated, three times in all. `Create`, `Delete`, copies, `UpdateImage` and `UpdateSidecar` are not.
- A machine that says for ever that it is at work is `wire.ErrAway` after 15 minutes, 2 hours for work on data. Downloads end with their context alone.
- `Save` and `Bring`, the runs on the backups, wait 5 minutes for a machine that says nothing and last up to 24 hours. They are not repeated.
- A context that ends does not end the work: a download goes on there, and the next one finds what has arrived.
- `ErrTerm`, `ErrPlacement` and `ErrProtocol` arrive as they are. Whoever calls has a rule for each, as `internal/fleet` does.

## Apps

`Provider.Apps` is the `run.Runtime` of that machine, and `Dial` leads to one port of one service of an app there; such a connection outlives a short cut and ends when the machine is away. Orders of apps are all repeatable, so one that was cut is given again, as those of the phone. Only `Do` is not: a program whose end nobody knows is `run.ErrUnavailable`, and whoever asked looks whether it did its work. A caller that gives up leaves an order that is on its way 3 seconds to arrive, so that the machine never starts what nobody knows of. States, names, sizes and log lines are checked like those of a phone, and an app that was not asked for is dropped.

## The machine itself

`Look`, `Upgrade` and `Leave` order what has no placement, `Speed` measures `link.CopyStreams` connections from there together, as a copy uses them, for three seconds at most. `Leave` is no error when the machine left before.

## What a machine says is not believed

Beyond the form that `wire` checks: ids and names are those that were asked for, states, kinds, sizes and image names are possible ones, lists are capped and without doubles, text for display is cleaned again, events come at most fifty a second. An answer that cannot be is `ErrUnavailable` for a question and `wire.ErrUnknown` for an order, with a line in the log that does not quote it.

## Not proven

`EgressAddr` is the address under which the phone reaches its machine. That the machine leads it on to the ways out of the main one is up to that machine and was not tried yet.
