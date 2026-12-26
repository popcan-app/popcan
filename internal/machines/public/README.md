# public

A machine as an exit: it opens public addresses for the apps of a phone on another machine.

- `New` makes the `Way` of this machine. `Dial` opens an address from here; `Open` does so for the main machine, over port 7330 of the tunnel; `Through` is the main machine's end of it, and `From` takes the one or the other.
- One connection carries one address: the line `CONNECT 198.51.100.7:443`, answered with `OK`, `REFUSED` or `FAILED`, then the bytes. No name and no other verb. A line has at most 80 bytes, and the answer is due within 10 seconds.
- Only public addresses open (`dialguard.Public`), and none of `Options.Closed`: the machine's own ones, which a firewall in front of it would not protect from the inside.
- At `wire.Names` a machine answers names itself, with the resolvers of its `/etc/resolv.conf`: DNS over TCP on this side, UDP on the other, TCP when the answer is cut short. The resolver of a machine is often a private address, so it is never named to the caller.
- `ErrRefused` and `ErrFailed` are about the address. A machine that took the connection and says nothing in time, or closes it, is `ErrFailed` too: only the tunnel says `wire.ErrAway`, which makes the exit count as down and may open the direct way.
