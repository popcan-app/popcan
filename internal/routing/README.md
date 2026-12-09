# routing

Pure rules for how device traffic leaves: DNS settings with resolver presets, WireGuard config parsing, and ordered
routing rules (app, device, domain, IP range, time of day) with first-match evaluation. A request carries the host name and, when known, the destination address, so `net` conditions match the address even when the host is a name.

`ParseWireGuard` reads configs the owner imports from a VPN provider, so it is a SEC-2 boundary (AGENTS.md): 16 KiB cap, exactly one peer, keys and endpoint checked, `FuzzParseWireGuard`. A rule whose exit was removed
stays and is reported, so the owner can repair it.

`Safety.LAN` says which of the server's own networks apps may not reach (DECISIONS 74): `auto` (also when left out) uses
`DetectLAN`, `off` none, `custom` the owner's `LANSubnets`. `CheckLAN` refuses an unknown mode, `custom` without subnets,
more than `MaxLAN` (16) and any prefix the device refuses (wider than /8 or /16 for IPv6, loopback, unspecified,
multicast, zoned or IPv4-mapped). `DetectLAN` takes the private (RFC 1918, ULA) and shared (100.64.0.0/10) prefixes of
interfaces that are up, skipping loopback, container runtime bridges by name (`docker*`, `br-*`, `veth*`, `cni*`,
`flannel*`, `cali*`, `cilium*`, `vxlan*`, `podman*`) and every prefix overlapping the excluded ones (the server's own
management network); `LANPrefixes` resolves the mode to a masked, sorted, deduplicated list of at most 16.
