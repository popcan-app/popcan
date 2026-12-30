# helper

A machine that works for the main machine of a Popcan elsewhere: `popcan helper`, in a container of the image the server runs in. It has no panel, no database, no Stash and no port outside the tunnel. `internal/app/helper.go` wires it; the tunnel comes in as an `Open`, which is `Through` over `internal/machines/link`.

## Orders

- `Take` checks an order in this order: term, a known id, protocol, form, placement. Only an order that passed all of them raises the term and the placement the machine knows. Both are on the disk before the order is, and the order is on the disk before its work begins. What cannot be written down is refused as `unavailable` and not begun.
- An order runs to its end without the line. The same id is never done twice; the last `wire.MaxOrders` are answered again, also after a restart. An order that was open when the process ended is `cut`: nobody knows how far it came, so the main machine looks and orders again under a new id. Every kind can be repeated; `exists` or `not-found` then means that it was done. A `phone.delete` that was cut off between the container and its volumes is finished by the next one, and by `machine.leave`.
- The orders on the disk hold no arguments, since those can hold a token.
- **Placement.** An order names the placement of the slot on this machine. A lower one than the machine knows is refused, a higher one is taken over. `phone.delete` has to name exactly the one that is known, so an old order never removes data that came back.
- At most 16 orders run at once, then `full`.
- A machine that speaks another version takes `machine.update` and `machine.leave` only, and answers facts.
- A start of this process starts no phone. The main machine says when, since the phone may run elsewhere by then.
- `phone.save` and `phone.bring` run the engine of `Options.Backups` on a copy of the phone, through the tunnel to the door of the main machine ([copies](../copies/README.md)). One runs at a time: a new one ends the one before. `phone.copy-remove` of its copy, `phone.delete` and `machine.leave` end it first.
- `phone.carry` brings one side of a copy of the phone up and lends its socket to the main machine at 7430, until `phone.carry-end`, `phone.carry-drop` or 26 hours. `phone.whole` says that the copy is whole; until then the engine starts nothing on its data. `phone.start` with a time starts it on trial: the engine stops it when no `phone.confirm` came ([devices/docker](../../devices/docker/README.md)). An engine that cannot answers `unsupported`.
- `main.*` go to `Options.Main`, a `Successor`, which makes this machine the main one or clears what is left of its time as one. Without it they are `unsupported`. `WishRole` asks root for the container of a server or of a helper.
- The facts name what lies here (`wire.Held`): the phone with its data, placement and trial, and the apps. When a part of it is not known, nothing is named.
- `Settings` gives a provider the image and the certificate of the order its call belongs to. Nothing of them is kept.

## Apps

`Options.Apps` is the runtime of server apps on this machine, over its own rootless engine. `Belong` tells it whose machine this is before anything runs. When its list cannot be opened, `Options.AppsLost` says why and the machine cannot leave. Without a runtime each order about an app is `unsupported` and the facts name no room.

- An order about an app names the placement of that app, which the runtime keeps and checks. It leaves the placement of the phone alone.
- The machine pulls images itself, from the registry, by digest and as nobody. The main machine sends none.
- The secrets of a plan come with `app.prepare`. The ledger has the order without them, and the runtime hands them to the engine for the container that needs them.
- 16 orders about apps may be under way beside 16 others, so downloads of apps never hold back the phone. When what is kept of the apps cannot be read, the machine takes no apps and still serves the phone.
- The apps are containers of the engine beside this process, so they go on when it ends or is updated.
- `machine.leave` stops the apps; with data it removes them, their data, the shared folders and the images, and starts the engine for that when it is off.
- This machine hears of its own apps only. What another one runs is in no order, question or fact.

## Leaving

`machine.leave` cuts the orders under way, stops the phone, with data removes it and its copies, and refuses every later order with `closed`. The machine answers until one minute after the main one was heard again, 24 hours at most, so that it hears of the end also over a line that broke, and then forgets the bond, the orders and the wishes. A crash in between begins that time again. When something could not be stopped or removed the order fails and the bond stays.

## Joining

`Join` reads `wire.Hello`, stops with `ErrStranger` unless the code was made by the machine that answers, opens the tunnel with the temporary key and sends its own. The key of its own is written down before it is sent, so the same code can be tried again after a lost answer or a crash; it is another one for another code. The bond is written last, in one piece with the key, and replaces a bond of before.

- A machine that belongs to the same main one names itself in `Join.Back` with its old key. It gets its row back with the phone on it, and the code is used. When that is refused the code stays open and it joins as a new one.
- A new one takes no phone along: `ErrPhone`, unless `DeletePhone` is set, which removes it with its data after the join.

## Without a main machine

After 30 days without a word from the main machine the phone stops, and its data stays. The machine goes on listening, and the main one starts the phone again when it is back. The time of the last word is written down once an hour, so a restart does not begin the 30 days anew. A machine whose main one lost its key therefore ends by itself; a new code typed on it takes it over sooner.

A machine that hears nothing for a minute, or just began, asks at the panel's address, and at the last one that worked, whether it was removed (`wire.RemovedPath`). A yes counts only with a proof by the main key for this very question and with a term that is not older than the known one; every other answer means nothing. Then its apps and its phone are turned off, again after a restart too (`removed.json`, which names the bond it is about and goes as soon as the main machine calls again), and their data stays until the owner deletes it there or joins the machine again. What did not turn off, for example because the engine of the apps is not up yet, is tried again every 2 seconds.

After a start no app is started before this machine knows whether it was removed: the main machine called, the panel's address answered anything, or nobody answered for a minute. While nobody answers it asks every 2 seconds. A removed machine starts none until the main machine calls it again.

## Connections

- 7400, 7300 and 7330 take the main machine alone.
- 7300 leads to the sidecar of the phone the last order named and nowhere else; the caller names no address. The sidecar asks for its token.
- The phone's sidecar finds its way out at port 7320 of this machine's address in the phone's network. The bytes go to 7320 of the main machine, which asks for the token.
- That address is the last one of the network and stays the same after an update, so the phone finds its way out again. When it is taken, the engine picks one.
- 7330 opens public addresses through `internal/machines/public`. It always answers; whether the machine is an exit is the owner's choice on the main machine, which asks only then.
- At most 256 connections each at 7300, at 7330 and on the way out.
- 7410 leads to a port of a service of an app that runs here, named in the first line (`wire.AppPort`), for the main machine alone, at most 1024 at once.

## Files

In `machine/` of the data directory: `main.json` (the key, all of `wire.Joined` and the address that worked last, mode 0600), `placed.json`, `orders.json`, `joining.json` while it joins, `earlier.json`, the bond of a machine that became the main server (`Join` tries it when that one was replaced, so it comes back as itself), and `heard.json`, when the main machine was heard last. Each is replaced as a whole and synced. A broken `orders.json` begins anew; the others stop the start.

In `phone/`: the end of a trial and the socket of a copy, both of the engine. `popcan helper` looks at the trials before it does anything else.

In `host/`: the wishes `apps`, `addresses` and `image`, which root's `popcan-wishes` reads ([host/README.md](../../../host/README.md)).

`Machine.Facts` leaves out what it cannot read. The disk is the one with the data directory, and networks are those this process sees, inside its container as the server does.

At `wire.PortShelf` the main machine reaches the [shelf](../shelf/README.md), when this machine has one. While backups lie there and nobody ran `popcan shelf allow`, `main.ground` and `main.begin` are refused with `shelf`.
