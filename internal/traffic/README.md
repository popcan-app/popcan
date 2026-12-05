# traffic

Server-side core of the device network proxy: the per-device CA and leaf cache, the
ClientHello reader, decrypt policies (`never`, `task`, `always`) with task windows tied
to slot leases, pinning evidence from client TLS alerts, and the flow ring the Internet
page reads. It has no I/O of its own; the sidecar listener and the API use it.
