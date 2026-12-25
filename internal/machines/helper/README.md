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
- `Settings` gives a provider the image and the certificate of the order its call belongs to. Nothing of them is kept.

## Leaving

`machine.leave` cuts the orders under way, stops the phone, with data removes it and its copies, and refuses every later order with `closed`. The machine answers for one minute more, so that the main one hears of it, and then forgets the bond, the orders and the wishes. A crash in between begins that minute again. When something could not be stopped or removed the order fails and the bond stays.

## Joining

`Join` reads `wire.Hello`, stops with `ErrStranger` unless the code was made by the machine that answers, opens the tunnel with the temporary key and sends its own. The key of its own is written down before it is sent, so the same code can be tried again after a lost answer or a crash; it is another one for another code. The bond is written last, in one piece with the key, and replaces a bond of before.

## Connections

- 7400, 7300 and 7330 take the main machine alone.
- 7300 leads to the sidecar of the phone the last order named and nowhere else; the caller names no address. The sidecar asks for its token.
- The phone's sidecar finds its way out at port 7320 of this machine's address in the phone's network. The bytes go to 7320 of the main machine, which asks for the token.
- That address is the last one of the network and stays the same after an update, so the phone finds its way out again. When it is taken, the engine picks one.
- 7330 opens public addresses through `internal/machines/public`. It always answers; whether the machine is an exit is the owner's choice on the main machine, which asks only then.
- At most 256 connections each at 7300, at 7330 and on the way out.
- 7410 (apps) is closed: no order starts an app yet.

## Files

In `machine/` of the data directory: `main.json` (the key and all of `wire.Joined`, mode 0600), `placed.json`, `orders.json`, and `joining.json` while it joins. Each is replaced as a whole and synced. A broken `orders.json` begins anew; the others stop the start.

In `host/`: the wishes `apps`, `addresses` and `image`, which root's `popcan-wishes` reads ([host/README.md](../../../host/README.md)).

`Machine.Facts` leaves out what it cannot read. The disk is the one with the data directory, and networks are those this process sees, inside its container as the server does.
