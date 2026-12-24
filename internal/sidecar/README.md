# sidecar

`popcan sidecar` runs in a container that shares the Android container's network namespace (`NetworkMode: container:<android>`), as uid 0 with every capability dropped, a read-only root filesystem and a tmpfs `/tmp` (docs/DECISIONS.md 2). It connects to the system app's abstract unix sockets, which are scoped to that namespace and admit uid 0, and serves them to the Popcan server over HTTP. `Client` is the server's side.

## API (port 7300 by default, `-listen`)

Every request needs `Authorization: Bearer <token>`; the token is read once from `-token-file` (default `/run/popcan/token`, at least 32 characters) and compared in constant time over its SHA-256. A configured token shorter than 32 characters authorizes nothing.

| Route                                |                                                                                                                                                                                                                                                  |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `GET /v1/health`                     | `{ok, device, peerUid}`: the sidecar is up; `device` when `@popcan.device` answered its hello; `peerUid` is the uid serving that socket (SO_PEERCRED)                                                                                            |
| `GET /v1/hello`                      | the device protocol hello (protocol, version, features)                                                                                                                                                                                          |
| `GET /v1/proto`                      | WebSocket byte tunnel to a new `@popcan.device` connection, one per call; binary messages both ways                                                                                                                                              |
| `GET /v1/sockets/{name}`             | WebSocket byte tunnel to a new connection of a side socket: `screen` (`@popcan.screen`), `files`, `logs`, `appdata`, `camera.feed` (`@popcan.camera.feed`), `audio` (`@popcan.audio`), `microphone` (`@popcan.microphone`); anything else is 404 |
| `PUT /v1/packages/uploads?id=&name=` | streams the body (exactly `Content-Length` bytes) into `@popcan.packages`; answers `{id, size, sha256}`                                                                                                                                          |

| `PUT /v1/net` | the device's `netplan.Sidecar` (at most 1 MiB, `netplan.Decode`); 200 `{generation}`, 409 `stale` for a generation below the applied one, 400 `bad_config`, 413 `too_large`; the data plane (`netdata`) refuses everything until the first config |
| `PUT /v1/net/blocklists/{id}` | a normalized block list (`ads`, `malware`, `adult`; at most 32 MiB), `Popcan-SHA256` must match the body; 400 `bad_blocklist` otherwise |
| `GET /v1/net/state` | `netplan.State`: applied generation (0 after a restart), listeners, the block lists held, and of the config held its egress address, guard and policy and uid digests |
| `POST /v1/net/replay` | a `traffic.ReplayRequest` (at most 64 KiB, `traffic.DecodeReplay`) the plane sends as the app (DECISIONS 123); 200 with one `traffic.EncodeEvent` line holding the flow (not put on the event stream), 400 `bad_params`, 403 `refused` (no config yet, the uid is not the package's, or its traffic is not decrypted now), 503 `busy` (4 at once) or `net_unavailable` |
| `GET /v1/net/events` | newline JSON `traffic.EncodeEvent` stream, one reader at a time: a new reader replaces the current one, whose stream ends; each write has a 30 s deadline; a queue of 4096 events holding at most 16 MiB of headers and bodies (above that a flow is queued without them and marked `truncated`), overflow counted and reported within 10 s as a `health` event of part `config` with error `dropped:<n>` |

The `net` routes ignore `peer`. `Client` implements `netplan.Client` (`PutNet`, `PutBlocklist`, `NetState`, `NetEvents`; `netplan.ErrStale` for 409) and `NetReplay` (`traffic.ErrReplayRefused` for 403). The config, and with it the device CA key and the egress token, stays in memory only.

Every route takes an optional `peer=<uid>`: the socket it opens must then be served by that uid (SO_PEERCRED), or the request fails with 502 `peer_mismatch` before a byte is sent. The server pins the system app's uid once, on a fresh device, and sends it on every request afterwards; abstract socket names have no owner, so this stops an app that bound the name while the system app restarted. `Client.WithPeer` adds the parameter and `ErrPeer` is the client's error for a mismatch.

Errors are `{"error":{"code"}}`: 401 `unauthorized`, 400 `bad_params`, 413 `too_large`, 503 `busy` or `device_unavailable`, 502 with the device's own code.

## Limits

- At most 16 tunnels of any socket (`MaxTunnels`) and 4 uploads (`MaxUploads`) at once; more answer 503 `busy`.
- Uploads up to 4 GiB (`MaxUpload`, the device's own cap), never buffered: the body is copied straight into the socket.
- Messages from the server through a tunnel are capped at 1 MiB; the device's output is not parsed here, the server's `deviceapi` client parses it (SEC-2).
- The data plane's ports (7310 to 7313) are bound when the sidecar starts, before the API answers.
- The container is expected to allow 256 MiB of memory and 256 pids (`ContainerMemory`, `ContainerPids`). The Go memory limit is three quarters of the container's own limit, read from the cgroup through `internal/memlimit` (192 MiB when there is none), and at most 8 processors are used. The caps add up to about 200 MiB when all are reached at once: three full block lists 72 MiB, 768 connections 50 MiB, 48 decrypted ones 48 MiB, the event queue 16 MiB and the name cache 16 MiB.
- Besides the token, the sidecar holds only the network config and block lists the server pushes, in memory; the pinned uid comes from the server with each request.

## Platform

`AbstractDialer` dials `@popcan.device`, `@popcan.packages`, `@popcan.screen`, `@popcan.files`, `@popcan.logs`, `@popcan.appdata`, `@popcan.camera.feed` and `@popcan.audio` (nothing else; `@popcan.web` is not tunnelled) on Linux through `net.Dial("unix", "@…")` and reads the server's uid with SO_PEERCRED (a connection whose credentials cannot be read is refused); elsewhere it returns `ErrUnsupported`. Tests use a `DialerFunc` over `deviceapitest`.

`popcan sidecar copy [-clean] SRC DST` (package `volcopy`) is the snapshot helper and runs in a separate short-lived container.
