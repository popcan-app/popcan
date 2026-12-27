# link

Both ends of the tunnel between the machines of one Popcan. `Serve` is the main machine's end, `Connect` that of a helper; both are a `wire.Net`. WireGuard runs in this process (`internal/wgnet`), over UDP or over a WebSocket at the panel's address. `popcan helper` uses its end; the server does not serve the other one yet.

## Main machine

- Who may enter is `wire.Desk.Peers` alone, read again when `Changed` closes, when a code runs out, and every 5 s after an error. While it cannot be read everybody stays. Without peers no UDP port is open and the handler answers 404.
- A machine that is removed loses its key first, then all its connections end, in both directions.
- `Listen` looks who calls before the first byte. `wire.PortOrders` is for everybody; any other port is for a machine that `MainOptions.Allow` lets in, and never for somebody who has only a code. It is asked for each connection, not again while one lasts. WireGuard ties an address to a key, so nobody speaks for another machine.
- `Orders` wraps the handler at `wire.PortOrders`: whoever has only a code reaches `POST wire.JoinPath` and gets 404 for the rest. `Caller` tells the handler who asks.
- `Dial` is `wire.ErrAway` at once for a machine that was silent for `Away`, and `ErrRefused` where nobody listens. `State` is when a machine was heard and over which way. A machine whose line loses packets of the full size counts as away, and `State.Small` is why.
- A port that cannot be opened is a line in the log and is tried again every 30 s; the WebSocket works without it.
- A machine may hold 1024 connections it opened, somebody who has only a code 16. What is more is closed.
- An address of a machine that was removed should not go to the next one at once: a connection that waits to be accepted has only its address.

## The WebSocket

- `ServeHTTP` is for `wire.LinkPath` and needs no session. The first packet within 5 s must be a WireGuard handshake whose first code was made with the main machine's key, and WireGuard must answer it within the same time, which it does only for a key that is let in. Until then every packet has to be such a handshake. Else the socket ends. At most 32 wait for that, 4 of one address, and 64 are open in all. A page of another site is refused by its origin.
- A binary message holds any number of packets, each with its length in two bytes before it, at most 2048. Up to 512 KiB wait to be sent. On the main machine what does not fit is lost, so that one slow machine never holds up another. A helper has one peer and waits instead, 200 ms once; if nothing moves meanwhile, what does not fit is lost until something does. A helper closes a socket on which nothing came for 30 s. The main machine closes one it sent nothing to for 30 s: it says hello to one socket of each machine that is let in, so a removed machine loses its socket too, however much it sends.

## Helper

- UDP is asked first, at all addresses of the main machine at once, and the first that answers is used. After 5 s without an answer the WebSocket gets its turn for 10 s, and so on without end.
- When nothing answers at the present addresses, the one that answered last and up to 3 places the main machine had before get a turn, one of them after each turn of the present ones. `HelperOptions.Around` names panels found nearby meanwhile, at first after 10 s and then less often, up to every 2 minutes. Each gets a turn, and the main key decides as for every other address.
- Both ends say hello every second. After 3 s of silence the helper starts a new handshake, again after 1.5 s, and after three tries every 4.5 s, so that a slow line can answer as well. WireGuard alone waits 15 s and more when the main machine lost its keys in a restart.
- The WebSocket wins whenever the main machine begins to answer in its turn, as after two of three restarts. So on it the helper asks over UDP after 10 s, then after twice as long each time and every 5 minutes at the least, with a handshake of its own and changes when that is answered. Everything else stays on the WebSocket meanwhile. The main machine answers a handshake the way it came, whatever arrives over the other one.
- The stack knows nothing of all this: connections outlive another way, another address and a cut of up to about two minutes. They end when one end restarts; a `Dial` that waits then asks again as soon as the line is back.
- A way counts as working only when a handshake over it was answered. A machine that was silent for 5 s gets nothing from the main machine before a new handshake, so a way on which only the helper's packets are lost is left after about 13 s.
- A handshake is small, so an answer to it says nothing about large packets. UDP works only once a packet of the full size went over it and came back; a WebSocket carries every size, so an answer that is late there changes nothing. Both ends ask for one, again every 20 s, and every second while no answer comes. UDP on which none comes back within 4 s is left for the WebSocket and asked again after an hour or at a new address; a connection waits 4 s at most for such a try, because the WebSocket stays open meanwhile. Without a panel's address the helper goes on asking over UDP and does not count as connected. A way that loses large packets later is left after 30 s.
- `wire.MTU` is 1200, so that a packet with all its headers fits into 1280 bytes, over IPv6 too. A smaller line works only when the kernel learns of it and cuts packets, or over the WebSocket.
- `SetAddresses` takes new addresses. The one that answered last (`HelperOptions.Last`) gets its turn whenever none of them answered over either way, until a new one did, and `Reached` is told which one that is, so a wrong new address does not cut a machine off for good. For joining, `Key` and `Address` are those of the code.

## Copies

- A line that loses packets gives each connection a speed of its own, so a large copy should use `CopyStreams` of them (`internal/serverapps/carry`). With 1 % lost and 40 ms, 16 carry twice as much as 8, on a clean line up to a quarter more. A home uplink of 20 Mbit/s is full with 8 already: 16 are about 5 % slower there and send a fifth of the packets again. Over the WebSocket more than one gains nothing.
- While a picture of the phone moves on any line, which is 32 KiB in a second at `wire.PortPhone` and not the small things the server asks all the time, and for 10 s after, all connections of `wire.PortCopies` and `wire.PortBackups` together get a quarter of the best second of the last minute before, at least 2 Mbit/s. The main machine does this alone, also for what comes in, because every byte passes it.

Tests run on `machinetest.Net`. Under the race detector all waiting times are doubled and fewer tests run side by side. `make load` measures copies over real sockets. Fuzzed: `FuzzNext`.
