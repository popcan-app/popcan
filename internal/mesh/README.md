# mesh

Devices of joined servers on the main server: HTTP/1.1 over iroh streams with the ALPN `popcan/mesh/1` (DECISIONS 70).

- `Node` runs on a joined server. It listens only while the roster has a main server, serves only that key, and passes
  the routes in `wire.go` to its own `api.Server` as the principal `server`. `Listen` gets the main server's key, so
  the helper refuses everyone else before they hold a connection; a new main server reopens the listener.
- `Hub` runs on the main server. `GET /api/v1/servers/devices` lists the devices of every joined server, and
  `/api/v1/devices/<device>.<server>/...` goes to the server that runs the device.
- `wire.go` holds the routes, the remote id and the checks on everything another server sends: names, states, features,
  sizes and content types.

Connections, requests in flight, headers and lists have caps on both sides. `Sync` closes the streams of servers that
left the roster.
