# mitm

The transparent proxy the phone sidecar runs. It reads the original destination (`SO_ORIGINAL_DST` on Linux), peeks
the ClientHello, asks for a decision, and either splices bytes or terminates TLS with a leaf from the phone CA, proxies
HTTP/1.1 to the real server (websocket upgrades fall back to splicing) and records each exchange. Client TLS alerts
are reported as pinning evidence, and so is a client that completes the handshake with our leaf and then closes
(close_notify, FIN or reset) within 2 seconds without sending a byte (`Closed`, DECISIONS 124): certificate pinners
that check the chain after the handshake, like OkHttp's `CertificatePinner`, do that and send no alert. Such a
connection is recorded as a decrypted flow with the error `client-closed`. A client that sent anything, an HTTP/2
preface included, or that kept the connection idle longer is not evidence. It keeps no state beyond one connection.
A panic ends the connection it happened in and nothing else; the log gets its stack without the value, which may be what an app sent.

A connection the proxy cannot decrypt passes through untouched, and its flow says so with `decrypted` false and a reason:
`protocol` when the app's ALPN list has no `http/1.1` (an app that speaks only HTTP/2; HTTP/2 is never intercepted),
`name` when no certificate can be made for the name the app asked for, `busy` when `Slot` gives no slot, and whatever
`Decide` answers (`pinned`, `upstream`, `policy`, ...). `Slot` is asked last, so only decrypted connections hold one.
`Upstream` reports a server that refused the connection opened in the app's place: a TLS alert, a certificate the roots
do not cover, no common version, or a client certificate it wants. Resets, timeouts, hang-ups and answers that are not TLS are not reported.
Evidence is kept under `Conn.PinHost()`, the name or, without one, the destination address (DECISIONS 257).

The head of every decrypted request and response (start line and headers) is at most 64 KiB; bodies are not limited. An
answer reaches the app in writes of up to 32 KiB, and what is there is sent before the proxy waits for more, so a stream is not held back. A
larger request is answered 431 without reaching the server, a larger response ends the connection, and the flow has the
error `header-size`.

A request goes to the server while its answer is read, so a server may answer first or ask for the body. Answers 1xx except
101 (`100 Continue`, `103 Early Hints`) reach the app at once and are not the answer the flow records; all heads of one answer
share the 64 KiB. `Expect: 100-continue` is passed on as it is. When the server refuses such an upload before the app
sent any of it, the app gets that answer with `Connection: close`. The rest of an upload that was answered early goes on while it moves.

`Copy` copies with a pooled 16 KiB buffer whatever the two ends implement; the data plane uses it for every splice.

`Replay` sends one `traffic.ReplayRequest` over a connection the sidecar already routed: TLS to the request's host
verified against the system roots (never the device CA), HTTP/1.1 with `Connection: close`, the app's headers and no
user agent of Popcan's own, the same 64 KiB response head limit; at most 4 MiB of the body is read, of which the flow
keeps `traffic.BodyCap`.
