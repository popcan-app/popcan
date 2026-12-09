# mitm

The transparent proxy each device sidecar runs. It reads the original destination (`SO_ORIGINAL_DST` on Linux), peeks
the ClientHello, asks for a decision, and either splices bytes or terminates TLS with a leaf from the device CA, proxies
HTTP/1.1 to the real server (websocket upgrades fall back to splicing) and records each exchange. Client TLS alerts
are reported as pinning evidence. It keeps no state beyond one connection.

`Copy` copies with a pooled 16 KiB buffer whatever the two ends implement; the data plane uses it for every splice.
