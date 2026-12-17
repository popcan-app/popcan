# modelhttp

The one way the server reaches model providers: one client, one `Post`.

- `New(base, timeout)` is bound to one address. With an empty base (a provider's public address) it refuses to connect to private addresses. With the owner's own address it may reach the home network: that is the only way there. Link-local addresses, the other known ones of cloud metadata, multicast and unspecified addresses are always refused, also behind NAT64. The check runs on the address a connection is about to open, so DNS cannot get around it.
- `Local(base)` says whether an address is on this server or the home network: loopback and private IPs, names without a dot, and `.local`, `.lan`, `.home`, `.internal`, `.home.arpa`, `.localhost`. A client for such an address connects to private addresses only, so a local connection cannot leave the network. What the server there passes on is out of sight. An owner's public-looking name that points home is reachable but counts as external.
- No redirect is followed, since it would take the key along, and no proxy setting is read.
- `WithCheck(ctx, check)` has `check` asked right before every request, repeats too; its error ends the call unsent. The Anthropic client in `internal/agent`, which has its own loop, asks `Check` as well.
- `Post` caps the answer (`Max`), repeats only when `Retry` is set (429, 5xx and failed connections, at most 3 tries, `Retry-After` up to 30 s) and answers with fixed errors that never hold what the provider said.

Tests: `TestAddresses`, `TestLocal`, `FuzzLocal`, `TestSizeAndTime`, `TestRetries`.
