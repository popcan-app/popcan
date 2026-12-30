# traffic

Server-side core of the device network proxy: the per-device CA and leaf cache, the
ClientHello reader, decrypt policies (`never`, `task`, `always`; an app without one gets the default of
`SetDefault`, `never` here and `always` as `internal/network` sets it, DECISIONS 117; `Inherit` drops an app's own
choice and an explicit `never` is kept, so it beats the default) with task windows tied
to slot leases, pinning evidence (client TLS alerts, and clients that close a decrypted connection at once after the
handshake without sending a byte; servers that refuse the connection opened in the app's
place, `Upstream`; two strikes within ten minutes pin a host for an app, DECISIONS 124, 257; `PinHost` gives the one spelling a host is kept under, an address when there is no usable name, and `Pin.Reason` is `pinned` or `upstream`; a strike against a pinned host renews the pin, so a list that is cut keeps the hosts in use), and the flow ring the Internet
page reads: the newest 2000 flows, fewer when they hold more than 64 MiB (`RingBytes`, DECISIONS 268). A flow carries the work that held its app (`Flow.Work`, set by the server at ingest, never taken from
the sidecar); `FlowFilter.Work` lists one work's flows; `Ring.OfWork` returns a work's flows after a sequence number (`Ring.Seq`), oldest first, with bodies. It has no I/O of its own; the sidecar listener and the API use it. A flow that Popcan sent again for an agent or a skill has `Replay` set.

`Ring.List` returns the newest flows first (at most 500, 200 by default) without bodies, filtered by package,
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

`decode` turns a captured body into what the app saw: `gzip` (multistream), `deflate` (zlib or raw), `br` and `zstd`, at most two layers, output capped at 4 MiB (more is returned cut and marked truncated), zstd windows and memory at 8 MiB; other encodings are `ErrUnsupported`. It has a fuzz target.

`sketch` describes bodies for agents within a budget: `Endpoint` (method, host, path with id-like segments as `{id}`, sorted query keys), `Of` (a contract of JSON, NDJSON or SSE events, forms, HTML titles, image sizes, text or binary; depth 6, 24 keys an object, samples of 40 runes, enums up to 5 values), `Merge` (presence per key across flows), `Grep` and `Select` (JSON paths). Credential keys and values (`SecretKey`, `SecretValue`, `MaskURL`) are always shown as `‹redacted›`. Every output is bounded (`MaxContract`, `Max`) and the package has fuzz targets.

`Replays` (DECISIONS 123) keeps, per flow id, what sending a request again needs: the package, work, uid,
destination address, SNI host, method, URL and the app's own request headers as the sidecar reported them, before the
ring redacts them. They never leave it except in a `ReplayRequest` to the phone's sidecar. `Keep` takes only decrypted
`GET` and `HEAD` requests over HTTPS to the host the app named, with a work and an app; hop-by-hop, `Host`,
`Content-Length`, `Expect`, `Range` and conditional headers (`If-None-Match`, `If-Modified-Since` and the rest) are
dropped, so the server answers in full. At most 512 are kept, each for 15 minutes (`ReplayMaxAge`), oldest first;
`Forget()` drops all kept replays, `ForgetApps` those of some apps. `Plan(work, id, change)` refuses another work's flow (`ErrReplayNoFlow`), an older one
(`ErrReplayExpired`) and the 201st replay of a work (`ErrReplayLimit`, counted for the last 256 works), spaces a work's replays
200 ms apart (`Wait`) and builds the request with `ReplayURL`: only the path (absolute, no `//`, no dot segments, no
`?`, `#`, `\`, spaces or controls, at most 2048 bytes) and the query (no `#`, spaces or controls) change; scheme, host and
port stay the app's. `ReplayRequest.Validate` is what the sidecar accepts (GET or HEAD, `https` to the named host, a
numeric destination, at most 64 headers without line breaks or dropped names); `EncodeReplay` and `DecodeReplay` carry it
(at most 64 KiB).

`Ring.Hide` takes secrets Popcan typed out of what agents and skills get: `OfWork` and `View` are hidden, `Get` and the panel's lists are not (DECISIONS 138).

The browser (`Browser`, `IsBrowser`) is `never` while the owner chose nothing for it, whatever the default: sites then see its own connection. The owner's choice, for the app or for one Android profile, wins, and `internal/netplan` and the sidecar decide the same. A WebView inside an app counts as that app.

The apps of the image that sign in to Google (`deviceapi.BundledPackages`, `Private`) are always `never`, in every Android profile: `Set` answers `ErrPrivate`, no window opens for them, and `List` names them so that the phone's plan leaves them alone (DECISIONS 163).
