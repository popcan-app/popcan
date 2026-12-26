# wgnet

A TCP/IP stack in this process (gVisor) that a WireGuard device of `golang.zx2c4.com/wireguard` uses as its interface. No root, no interface of the kernel, no capabilities: connections live in the stack alone and can never fall back to the host's network. The exits (`internal/exits/wireguard`) stand on it.

- `New(addresses, mtu)` makes the stack with its own addresses. A `Tun` is a `tun.Device`; the WireGuard device it is given to closes it.
- `Dial` and `Listen` speak TCP to and at an address and port. `Dial` is `ErrRefused` where nobody listens; its other errors are those of the stack, so whoever hands them on puts its own in their place. `Listen` answers an error for an address that is not this end's and for a port in use. The stack knows TCP and ICMP only and passes nothing on between peers.
- `Measure` asks an IPv4 address in the tunnel for an echo of the full packet size, and `Measured` is when the last one came back. The other end needs nothing for it but this stack. A question goes past the packets that wait, and one that finds no room is dropped.
- `Steady` is for a tunnel whose both ends are ours, before the first connection: what was lost is sent again after 3 s at most, a connection gives up only after about two minutes without an answer, and asks an idle other end every 30 s whether it still knows it. The exits keep the stack's own times.
- `Close` is safe with traffic in both directions: it ends senders and readers through a channel of its own and never closes the one packets go through. The library's `tun/netstack` does, which panics when the stack answers a packet meanwhile and hangs when nobody reads. Open connections and listeners end with an error.
- In a `Steady` tunnel TCP hands the stack large pieces that are cut into packets once (gVisor's GSO). The exits do without. At most 1024 packets wait to be sent, and whoever sends waits while the queue is full.
- WireGuard gets one packet at a time (`BatchSize` 1). With several the kernel takes half the time for each, but they arrive in bursts, and what does not fit into the UDP buffer of the other end is lost. With `net.core.rmem_max` 7500000 nothing is lost and a clean line carries twice as much; between two data centres it was no faster.
- TCP is gVisor's with one patch (`tcp/`): without it a connection crawls for seconds or minutes after a loss of all that is under way, also through a cut of some 10 ms.
- Packets that come in are not put together (gVisor's GRO): connections stalled with it on Linux.
- On a line with a delay the UDP buffer of the kernel decides. With the usual `net.core.rmem_max` of 208 KiB a line of 40 ms carries about a tenth of what it does with 7.5 MB, which the library asks for.
- It sends no event that the interface is up. The library would start the device by itself on one.
- `Stack` is for options `Tun` has no call for.

Close under traffic is tested in `internal/exits/wireguard`, with real peers.

`make load` measures it: `BenchmarkStreams`.
