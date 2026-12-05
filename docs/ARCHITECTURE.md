# Architecture

```
browser ── /api/v1 (huma, OpenAPI) ── popcan server ── docker.sock ── per device:
          /api/v1/devices/{id}/screen (WS)     │            ┌ android container (device:16), named data volume
          /mcp (MCP)                           │            └ sidecar container (popcan sidecar), netns of the android
                                               │                 ├ @popcan.device / @popcan.packages … (abstract sockets)
                                               └── sidecar API ──┤ MITM and route listeners in the device netns
                                                  (token, internal network)
```

- **Server** (`popcan server`): one process, SQLite in `$POPCAN_DATA`, serves the panel, the API and MCP. `internal/app` wires it.
- **Sidecar** (`popcan sidecar`, same binary): runs in a container that shares the Android container's network namespace, so it can `connect()` to the system app's abstract sockets as uid 0 (the system app admits root). It exposes them to the server as WebSocket byte tunnels on a port in the internal `popcan-devices` network, authenticated by a per-device bearer token the server mints and passes as a file. It also hosts the transparent MITM and route listeners. It holds no policy; the server pushes it.
- **Device client** (`internal/deviceapi`): the typed JSON-lines client of the device protocol (`device/docs/PROTOCOL.md`), one connection per executor, events on a dedicated connection.
- **Provider** (`internal/devices` contract; `devices/docker` over the Docker Engine API on the unix socket, `devices/fake` for tests and `popcan dev`).
- **Slots** (`internal/slots`): displays, leases, priorities and preemption (PLAN §6).
- **Agent platform**: `internal/mcp`, `internal/skills` (TypeScript modules transpiled by esbuild, run in goja through `internal/scripthost`), agent tools.

## Trust boundaries

- The panel holds no secrets; the session cookie is HttpOnly, SameSite=Strict, and cookie-authenticated writes need the `X-Popcan: 1` header.
- Everything a device sends is untrusted (SEC-2): parsed in `internal/deviceapi` with line and message caps.
- Model and script output never grants anything (SEC-12).
