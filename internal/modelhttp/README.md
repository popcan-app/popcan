# modelhttp

The one way the server reaches model providers: one client, `Post` for a whole answer and `Stream` for one in pieces.

- `New(base, timeout)` is bound to one address. With an empty base (a provider's public address) it refuses to connect to private addresses. With the owner's own address it may reach the home network: that is the only way there. Link-local addresses, the other known ones of cloud metadata, multicast and unspecified addresses are always refused, also behind NAT64. The check runs on the address a connection is about to open, so DNS cannot get around it.
- `Local(base)` says whether an address is on this server or the home network: loopback and private IPs, names without a dot, and `.local`, `.lan`, `.home`, `.internal`, `.home.arpa`, `.localhost`. A client for such an address connects to private addresses only, so a local connection cannot leave the network. What the server there passes on is out of sight. An owner's public-looking name that points home is reachable but counts as external.
- No redirect is followed, since it would take the key along, and no proxy setting is read.
- `WithCheck(ctx, check)` has `check` asked right before every request, repeats too; its error ends the call unsent.
- `Post` caps the answer (`Max`), repeats only when `Retry` is set (429, 5xx and failed connections, at most 3 tries, `Retry-After` up to 30 s) and answers with fixed errors that never hold what the provider said.
- `Get` reads a list of a provider under the same rules, without a body.
- `Stream` reads server-sent events under the same rules and the same cap. It repeats only a call that was not taken, never one that began to answer. A server that answers with something else than events gets its whole answer returned. Whether the last event came is for the caller to check (DECISIONS 284).

Tests: `TestAddresses`, `TestLocal`, `FuzzLocal`, `TestSizeAndTime`, `TestRetries`, `TestEvents`, `TestAStreamIsRepeatedOnlyBeforeItBegins`, `FuzzEvents`.
