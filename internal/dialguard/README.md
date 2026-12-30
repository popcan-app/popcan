# dialguard

Which addresses the server's own outgoing connections may open: one list of policies instead of one rule per client.

| Policy    | Reaches                                             | Used by                                                                                                                                                                                                                                                                                                                     |
| --------- | --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Public`  | the internet alone                                  | agents' `fetch`, the npm registry, store pictures, app update sources, MCP servers without `private`, model providers' own addresses, links of messages, the way out of agents' containers (with more rules of `internal/app`), Cloudflare's API and edge for the tunnel, the alias services, the registries of server apps |
| `Network` | the internet and the home network, not this machine | webhooks, places for backups                                                                                                                                                                                                                                                                                                |
| `Home`    | the internet, the home network and this machine     | `private` MCP servers, an owner's model address with a public-looking name                                                                                                                                                                                                                                                  |
| `Near`    | the home network and this machine alone             | an owner's model address that looks local                                                                                                                                                                                                                                                                                   |

- Cloud metadata, link-local, multicast, broadcast and unspecified addresses are refused under every policy, also when an IPv6 address holds one: mapped, compatible, translated, NAT64 (also the prefix for a network's own, wherever the IPv4 address stands in it), 6to4, Teredo (server and client) and ISATAP. `Network` refuses this machine in all of these forms too. The zero policy allows nothing.
- `Public` also refuses shared, benchmark, documentation, site-local and other reserved ranges, and all of these forms but the mapped one and ISATAP as a whole.
- `Near` takes a private address as it is, mapped or behind the well-known NAT64 prefix, in no other form.
- `Within` compares an address, with what is inside it, with networks of the caller's own. A translation prefix out of a provider's or an owner's own range cannot be recognised by its form.
- `Control` goes into `net.Dialer.Control`: it sees the address a connection is about to open, after the name was resolved and for every redirect. It takes TCP only and answers the caller's own error. `Control(allow, refused)` is the same for a rule of the caller.
- A client with a guard must not use a proxy (`Transport.Proxy` nil), or only the proxy's address is checked.
- `internal/telephony/fritzbox` takes what both `Near` and `Network` allow: the home network alone, without this machine.

Tests: `TestPolicies`, `TestControl`, `TestADialerIsRefusedAfterTheNameResolved`, and the tests of each caller.
