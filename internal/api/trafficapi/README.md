# trafficapi

HTTP operations behind the Internet page and an app's page: per-app decrypt policies and consent, task windows, recent
flows with their captured bodies, pinned hosts, and the device's interception CA.

Every app without a choice of its own is captured and decrypted by default (DECISIONS 117). `traffic-policy-put` takes
`never`, `task` and `always` as the owner's choice for one app, and `default` to drop it. `traffic-capture` answers
what happens to one app now (`network.Capture`): the mode, whether it is the owner's own, the default, a state (`on`,
`window`, `owner-off`, `default-off`, `no-consent`, `restart`) and the hosts the app pinned.

`traffic-flows` takes `package`, `host`, `exit` (an exit id, `direct` or `block`), `rule` (a rule id), `after` and
`limit`; the filters combine with AND (`traffic.Ring.List`).

`traffic-flow` returns the bodies decoded (`gzip`, `deflate`, `br`, `zstd` through `traffic/decode`, at most 4 MiB);
`binary` is set when a body is not UTF-8 text or its encoding cannot be undone.
