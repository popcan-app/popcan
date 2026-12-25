# routing

Pure rules for how phone traffic leaves: DNS settings with resolver presets, WireGuard config parsing, and ordered
routing rules (app, domain, IP range, time of day) with first-match evaluation. App conditions match either an exact package target (`com.pkg` or `com.pkg@10`) or, when unqualified (`com.pkg`), any profile of that package. A request carries the host name and, when known, the destination address, so `net` conditions match the address even when the host is a name.

`ParseWireGuard` reads configs the owner imports from a VPN provider, so it is a SEC-2 boundary (AGENTS.md): 16 KiB cap, exactly one peer, keys and endpoint checked, `FuzzParseWireGuard`.

`ParseOpenVPN` reads `.ovpn` profiles, the same boundary (`FuzzParseOpenVPN`): 64 KiB cap, no NUL, OpenVPN's quoting
and comments, at most 16 tokens of 512 bytes a line and 32 KiB a block. Certificates (`<ca>`, `<cert>`,
`<extra-certs>`, at most 16 each) and the key (`<key>`, PKCS#8, PKCS#1 or EC; an encrypted key is unsupported) must be
inline and parse, and are re-encoded; `<tls-auth>` and `<tls-crypt>` must be a 2048-bit static key, `<tls-crypt-v2>` a
client key of at most 4 KiB, and only one of the three. A profile needs a remote (at most 16; `host [port] [proto]`,
the host an IP literal or a name of letters, digits, dots and dashes), a CA, and a client certificate with its key or
`auth-user-pass` (an inline `<auth-user-pass>` login is returned as `InlineUsername`/`InlinePassword`, never stored by
this package). Options that run programs or reach outside the profile are `ErrOpenVPNUnsupported`: scripts (`up`,
`down`, `tls-verify`, …), `plugin`, `management*`, `config`, `cd`, `chroot`, `daemon`, `log`, `status`, `user`,
`group`, `dev-node`, proxies, PKCS#11 and PKCS#12, `secret` (static-key mode), server mode, `ifconfig`, `tap` devices,
`<connection>` blocks and certificates or keys given as files. Values kept (cipher and digest names, TLS ciphers,
`verify-x509-name`, compression, `tun-mtu`, `ping`/`ping-restart`/`keepalive`, `dhcp-option DNS`) are checked against
narrow character sets so that rendering them can never add a line; everything else is ignored. A rule whose exit was removed
stays and is reported, so the owner can repair it.

`Safety.LAN` says which of the server's own networks apps may not reach (DECISIONS 74): `auto` (also when left out) uses
`DetectLAN`, `off` none, `custom` the owner's `LANSubnets`. `CheckLAN` refuses an unknown mode, `custom` without subnets,
more than `MaxLAN` (16) and any prefix wider than /8, or /16 for IPv6 outside `fc00::/7`, and loopback, unspecified,
multicast, zoned or IPv4-mapped ones. `PrivateLAN` is every private range, what `auto` means in a container (DECISIONS 384). `DetectLAN` takes the private (RFC 1918, ULA) and shared (100.64.0.0/10) prefixes of
interfaces that are up, skipping loopback, container runtime bridges by name (`docker*`, `br-*`, `veth*`, `cni*`,
`flannel*`, `cali*`, `cilium*`, `vxlan*`, `podman*`) and every prefix overlapping the excluded ones (the server's own
management network); `LANPrefixes` resolves the mode to a masked, sorted, deduplicated list of at most 16.

`Choose` picks the exit for a declared country and tag (DECISIONS 150): among the exits that are up and fit, the one with the lowest id, so equal input gives an equal choice.
