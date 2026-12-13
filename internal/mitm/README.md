# mitm

The transparent proxy each device sidecar runs. It reads the original destination (`SO_ORIGINAL_DST` on Linux), peeks
the ClientHello, asks for a decision, and either splices bytes or terminates TLS with a leaf from the device CA, proxies
HTTP/1.1 to the real server (websocket upgrades fall back to splicing) and records each exchange. Client TLS alerts
are reported as pinning evidence. It keeps no state beyond one connection.

The head of every decrypted request and response (start line and headers) is at most 64 KiB; bodies are not limited. A
larger request is answered 431 without reaching the server, a larger response ends the connection, and the flow has the
error `header-size`.

`Copy` copies with a pooled 16 KiB buffer whatever the two ends implement; the data plane uses it for every splice.

`Replay` sends one `traffic.ReplayRequest` over a connection the sidecar already routed: TLS to the request's host
verified against the system roots (never the device CA), HTTP/1.1 with `Connection: close`, the app's headers and no
user agent of Popcan's own, the same 64 KiB response head limit; at most 4 MiB of the body is read, of which the flow
keeps `traffic.BodyCap`.
