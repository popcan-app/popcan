# traffic

Server-side core of the device network proxy: the per-device CA and leaf cache, the
ClientHello reader, decrypt policies (`never`, `task`, `always`) with task windows tied
to slot leases, pinning evidence from client TLS alerts, and the flow ring the Internet
page reads. A flow carries the work that held its app (`Flow.Work`, set by the server at ingest, never taken from
the sidecar); `FlowFilter.Work` lists one work's flows. It has no I/O of its own; the sidecar listener and the API use it.

`Ring.List` returns the newest flows first (at most 500, 200 by default) without bodies, filtered by device, package,
a host substring, `Exit` (an exit id or `block` matches exactly; `direct` also matches flows that carry no exit) and
`Rule` (the exact rule id the sidecar reported), all combined with AND.

`EncodeEvent` and `DecodeEvent` are the sidecar's event stream (`GET /v1/net/events`, DECISIONS 53): exactly one of
`flow` (with the `exit` it took and the `rule` that chose it, at most 32 bytes), `alert`, `dns` (a query: app, name,
type, exit, block list, rcode, latency; `uid` -1 when the asking app could not be found), `miss` (`owner`, `uid` or
`host` lookups that failed, counted) and `health` (`tcp`, `dns` for the steering listener, `dns-route` for routed apps'
lookups, `mitm`, `config`, `egress` or `exit:<id>`) per line, at most 1 MiB, every string capped and checked as UTF-8; anything else is refused.

`ParseDNSQuestion` and `ParseDNSAnswer` read the DNS messages the sidecar's listeners take from apps and get back from
upstreams (`golang.org/x/net/dns/dnsmessage`): at most 512 bytes over UDP and 64 KiB over TCP and DoH, exactly one
`IN` question with a hostname-shaped name, no records in a query besides one OPT, at most 64 answers, an answer only for
the question and ID that was asked. `HTTPHost` reads the `Host` of a plain HTTP request head (at most 16 KiB).
`FuzzDNSWire` covers all three.
