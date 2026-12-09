# Architecture

```
browser ── /api/v1 (huma, OpenAPI) ── popcan server ── docker.sock ── per device:
          /api/v1/devices/{id}/displays/{n}/video|stream (WS) │            ┌ android container (device:16), named data volume
          /mcp (MCP)                           │            └ sidecar container (popcan sidecar), netns of the android
                                               │                 ├ @popcan.device / @popcan.packages … (abstract sockets)
                                               └── sidecar API ──┤ MITM and route listeners in the device netns
                                                  (token, internal network)
```

- **Server** (`popcan server`): one process, SQLite in `$POPCAN_DATA`, serves the panel, the API and MCP. `internal/app` wires it.
- **Sidecar** (`popcan sidecar`, same binary): runs in a container that shares the Android container's network namespace, so it can `connect()` to the system app's abstract sockets as uid 0 (the system app admits root). It exposes them to the server as WebSocket byte tunnels on a port in the internal `popcan-devices` network, authenticated by a per-device bearer token the server mints and passes as a file. It also hosts the transparent MITM and route listeners. It holds no policy; the server pushes it.
- **Device client** (`internal/deviceapi`): the typed JSON-lines client of the device protocol (`device/docs/PROTOCOL.md`), one connection per executor, events on a dedicated connection. Optional features are gated on the hello's feature list, so the client can later be swapped for the device repository's `proto` package.
- **Fleet** (`internal/fleet`): the `devices` table (desired state), lifecycle through the provider, per running device a dedicated events connection with reconnect and a bounded pool of request connections, bounded event fan-out, and the shell counts. `internal/api/devicesapi` puts the HTTP API and the display stream on top of it.
- **Image** (`images/popcan/Dockerfile`): one distroless image, with the static `popcan-link` beside `popcan`, runs both `popcan server` (non-root) and `popcan sidecar` (the provider starts it as uid 0 with every capability dropped, a read-only root filesystem and pids/memory limits).
- **popcan-link** (`crates/popcan-link`, Rust): the iroh endpoint, a child process of `popcan server` while the relay is on. `internal/link/iroh` starts it, renews its relay ticket and turns QUIC streams into `net.Conn`s over a `0600` unix socket (`contracts/docs/LINK.md`).
- **Other servers** (`internal/peers`, `internal/mesh`): `peers` runs the join protocol over iroh or direct TLS and keeps the roster. `mesh` carries a closed set of the device API over `popcan/mesh/1`: the main server's panel and API address a device of a joined server as `<device>.<server>`, and the joined server answers only its approved main server.
- **Provider** (`internal/devices` contract; `devices/docker` over the Docker Engine API on the unix socket, `devices/fake` for tests and `popcan dev`).
- **Slots** (`internal/slots`): displays, leases, priorities and preemption (PLAN §6), and `slots.Named` for server-level resources (phone lines, aliases, accounts).
- **Works** (`internal/work`): one work per chat loop, run, task and MCP call (or explicit MCP lease); every agent, MCP and skill device call passes its lease (DECISIONS 83). A work takes everything it needs at once and, to add anything, gives it all up and queues for the whole new set, so leases cannot deadlock. `internal/trace` keeps each work's journal (`trace_records`, blobs under `traces/`), and traffic flows carry the work that held their app.
- **Live app data** (`internal/applive`): agents' `appdata_query` (base set), `appdata_grep` and `appdata_diff` (skill group) and skills' `appdata` module read apps' SQLite databases through the device's `appdata.query` inside the work's lease on the app: one read statement, at most 1 s and 200 rows, a summary of at most 1.5 KB cached per file size and time, credential columns masked for agents (DECISIONS 84).
- **Calls** (`internal/calls` on the `internal/voice` contract): Popcan is a SIP back-to-back agent (DECISIONS 81). `internal/voice/sipua` registers SIP accounts at providers and runs the endpoint for the owner's SIP phones; `internal/softphone` is the panel's WebRTC leg; `internal/calls` routes, bridges G.711 audio, records and takes voicemail.
- **Agent platform**: `internal/mcp`, `internal/skills` (TypeScript modules transpiled by esbuild, run in goja through `internal/scripthost`), agent tools.

## Trust boundaries

- The panel holds no secrets; the session cookie is HttpOnly, SameSite=Strict, and cookie-authenticated writes need the `X-Popcan: 1` header.
- Everything a device sends is untrusted (SEC-2): parsed in `internal/deviceapi` with line and message caps. App data archives and the databases in them are parsed in `internal/appdata`, which keeps only SQLite files and opens copies read-only. Agents and skill code read apps' databases live through `appdata.query` in `internal/applive`, which tokenizes their statements, keeps each to one read statement of at most 1 s and masks credential columns for agents (DECISIONS 84). Screenshots are re-encoded on the server before they reach a browser; icons are checked to be PNGs.
- The sidecar admits only its own device's token (constant-time compare); the token lives in a per-device volume, never in the container's environment or labels, and is never logged.
- The display streams (`video`: the device's H.264 from `@popcan.screen`, decoded in the panel with WebCodecs; `stream`: polled JPEG screenshots, the fallback), the camera feed (JPEG frames from the browser's camera to `@popcan.camera.feed`, rate-limited), the sound (`audio`: the device's Opus packets from `@popcan.audio`, 48 kHz stereo, each with an 8-byte big-endian timestamp; a slow listener loses packets instead of growing a queue) and the package upload are raw handlers: a bearer token, or the session cookie with a same-origin `Origin` (and `X-Popcan: 1` for writes); both need `devices.write`.
- Model and script output never grants anything (SEC-12).
- Calls are accepted only on the unguessable contact of our own registrations or from SIP phone logins that passed digest authentication; caller ids decide nothing but refusals. `/api/v1/calls/live` and call audio are for the owner's session only.
