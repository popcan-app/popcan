# sidecar

`popcan sidecar` runs in a container that shares the Android container's network namespace (`NetworkMode: container:<android>`), as uid 0 with every capability dropped, a read-only root filesystem and a tmpfs `/tmp` (docs/DECISIONS.md 2). It connects to the system app's abstract unix sockets, which are scoped to that namespace and admit uid 0, and serves them to the Popcan server over HTTP. `Client` is the server's side.

## API (port 7300 by default, `-listen`)

Every request needs `Authorization: Bearer <token>`; the token is read once from `-token-file` (default `/run/popcan/token`, at least 32 characters) and compared in constant time over its SHA-256. A configured token shorter than 32 characters authorizes nothing.

| Route                                |                                                                                                         |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| `GET /v1/health`                     | `{ok, device}`: the sidecar is up; `device` when `@popcan.device` answered its hello                    |
| `GET /v1/hello`                      | the device protocol hello (protocol, version, features)                                                 |
| `GET /v1/proto`                      | WebSocket byte tunnel to a new `@popcan.device` connection, one per call; binary messages both ways     |
| `PUT /v1/packages/uploads?id=&name=` | streams the body (exactly `Content-Length` bytes) into `@popcan.packages`; answers `{id, size, sha256}` |

Errors are `{"error":{"code"}}`: 401 `unauthorized`, 400 `bad_params`, 413 `too_large`, 503 `busy` or `device_unavailable`, 502 with the device's own code.

## Limits

- At most 16 tunnels (`MaxTunnels`) and 4 uploads (`MaxUploads`) at once; more answer 503 `busy`.
- Uploads up to 4 GiB (`MaxUpload`, the device's own cap), never buffered: the body is copied straight into the socket.
- Messages from the server through a tunnel are capped at 1 MiB; the device's output is not parsed here, the server's `deviceapi` client parses it (SEC-2).
- The sidecar holds no policy and no state besides the token.

## Platform

`AbstractDialer` dials `@popcan.device` and `@popcan.packages` (nothing else) on Linux through `net.Dial("unix", "@…")`; elsewhere it returns `ErrUnsupported`. Tests use a `DialerFunc` over `deviceapitest`.

`popcan sidecar copy [-clean] SRC DST` (package `volcopy`) is the snapshot helper and runs in a separate short-lived container.
