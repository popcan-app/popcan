# exitspeed

Measures the throughput of one VPN exit from the server (the VPN menu's "Speed test", `net-exit-speed`, DECISIONS 79).
`Run` downloads from one address and uploads to another over HTTP(S), with every connection made through
`Options.Dial`, which `netapply` binds to `exits.Pool.Dial` for the chosen exit. Nothing reaches the host's own network:
the test host's name is resolved with DNS over TCP to the exit's own DNS servers (from its config), or to 1.1.1.1 and
9.9.9.9 through the exit when it names none; `A` is asked first, then `AAAA`; loopback and unspecified answers are
refused.

Guarantees:

- Bounded: the download reads at most 25 MiB and the upload sends at most 10 MiB of zeros, each phase stops after 10 s
  (whatever was moved by then is the result) and the whole run after 40 s. The upload body is chunked: after 10 s it
  ends instead of being cut, so the count only holds bytes the server read before it answered, never bytes still
  sitting in the tunnel's send buffer; an exit too slow to drain them within another 10 s fails with `ErrFailed`. One connection, no redirects, no
  compression, response headers at most 16 KiB; the upload's answer is read up to 64 KiB and discarded.
- Rates are bits per second over the time the bytes moved: the download from its response headers to its last byte,
  the upload from the first body byte the transport read to the server's answer.
- Cancelling the context stops the run and returns `context.Canceled`.
- Errors carry no content: `ErrTarget` (an address that is not `http`/`https` with a host name or IP literal, a port in
  range, no user info or fragment, at most 2048 bytes), `ErrResolve`, `ErrFailed` (anything else: a refused or failing
  connection, TLS, a non-200 download or non-2xx upload), and `exits.ErrDown`/`exits.ErrUnknown` from the pool.
- The test server's answers are only counted and discarded; DNS answers go through `traffic.ParseDNSAnswer`.

The default addresses (`DefaultDownload`, `DefaultUpload`) are Cloudflare's public speed test endpoints, which need no
account and are the defaults of the settings `network.speedTestDownload` and `network.speedTestUpload`, with which the
owner replaces them; both settings are checked with `CheckURL` when they are saved (an empty upload address skips the
upload). The phase timers come from `Options.AfterFunc` (default `time.AfterFunc`) so tests cut phases without the
wall clock.
