# fence

The wall around the tunnel's helper (DECISIONS 296; [internal/tunnel](../README.md) says why). `Inside` runs as `popcan sidecar fence` in a container without a network, whose loopback the helper shares. `Outside` runs in the server. Between them is one HTTP/2 connection over the container's standard input and output, with `Inside` as the client.

| On the loopback  | Stream                                                     | Where the server takes it                                                      |
| ---------------- | ---------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `127.0.0.1:8080` | `POST /open/panel`                                         | the panel's port                                                               |
| `127.0.0.1:8081` | `POST /open/pages`                                         | the pages' port                                                                |
| `127.0.0.1:8082` | `POST /open/apps`                                          | the port for the pages of server apps                                          |
| `127.0.0.1:7844` | `POST /open/edge-a`                                        | `region1.v2.argotunnel.com:7844`                                               |
| `127.0.0.2:7844` | `POST /open/edge-b`                                        | `region2.v2.argotunnel.com:7844`                                               |
| `127.0.0.1:7843` | `GET /api/v1/root-ca`, `POST /api/v1/bootstrap`, no others | the same path at `https://api.cftunnel.com`, at most 64 KiB each way           |
| `127.0.0.1:7842` | `POST /ready/{n}` when the number of connections changes   | `Ends.Ready`; the helper's own `/ready` is read every 2 s, at most 4 KiB of it |

- The other side names an end and never an address; anything else is refused before a connection opens (`TestNothingElseCanBeOpened`).
- Cloudflare's names must resolve to public addresses (`dialguard.Public`).
- At most 240 connections at once to each of the three ports and 16 to each server of the edge; no end takes the places of another. A side that is done sending can still receive. A ping every 30 s finds a link that hangs.
- When the link ends, both sides end.

## The proxy

`Proxy` runs as `popcan sidecar fence proxy` for a run of restic (`internal/devices/docker`, Backups) and `Addresses.Serve` in the server, over the same kind of link. On the loopback, at `127.0.0.1:3128`, it is an HTTP proxy that takes `CONNECT` and plain requests; each connection becomes `POST /open/<host:port>`.

- The server compares the address with `Allowed`, exactly but for the case of letters, before it opens anything (`TestTheProxyReachesItsAddressesAndNoOther`). It reads no HTTP of the program: that stays in the container.
- Names must resolve to the internet or the home network, never to this machine, link-local or metadata addresses (`dialguard.Network`).
- At most 64 connections at once.
- `ErrAway` ends the work when a connection could not be opened and for a minute after it none was, and no byte moved on the others.

`HelperArgs` are `cloudflared`'s arguments for these ports. `--edge` and `--tunnel-api-url` are options it does not document, so a new version of the image needs a look at them.
