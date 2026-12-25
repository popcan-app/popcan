# wgnet

A TCP/IP stack in this process (gVisor) that a WireGuard device of `golang.zx2c4.com/wireguard` uses as its interface. No root, no interface of the kernel, no capabilities: connections live in the stack alone and can never fall back to the host's network. The exits (`internal/exits/wireguard`) stand on it.

- `New(addresses, mtu)` makes the stack with its own addresses. A `Tun` is a `tun.Device`; the WireGuard device it is given to closes it.
- `Dial` and `Listen` speak TCP to and at an address and port. `Listen` answers an error for an address that is not this end's and for a port in use. The stack knows TCP and ICMP only and passes nothing on between peers.
- Errors of `Dial` are those of the stack; whoever hands them on puts its own in their place.
- `Close` is safe with traffic in both directions: it ends senders and readers through a channel of its own and never closes the one packets go through. The library's `tun/netstack` does, which panics when the stack answers a packet meanwhile and hangs when nobody reads. Open connections and listeners end with an error.
- One packet at a time (`BatchSize` 1), at most 1024 waiting to be sent.
- `Stack` is for options `Tun` has no call for.

Close under traffic is tested in `internal/exits/wireguard`, with real peers.
