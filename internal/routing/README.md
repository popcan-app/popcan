# routing

Pure rules for how device traffic leaves: DNS settings with resolver presets, WireGuard config parsing, and ordered
routing rules (app, device, domain, IP range, time of day) with first-match evaluation. A request carries the host name and, when known, the destination address, so `net` conditions match the address even when the host is a name.

`ParseWireGuard` reads configs the owner imports from a VPN provider, so it is a SEC-2 boundary (AGENTS.md): 16 KiB cap, exactly one peer, keys and endpoint checked, `FuzzParseWireGuard`. A rule whose exit was removed
stays and is reported, so the owner can repair it.
