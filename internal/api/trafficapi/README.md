# trafficapi

HTTP operations under `/api/v1/traffic` behind the Internet page and an app's page: per-app decrypt policies (`pkg` or `pkg@<user>`) and consent, task windows, recent
flows with their captured bodies, pinned hosts, and the phone's interception CA.

Every app without a choice of its own is captured and decrypted by default (DECISIONS 117). `traffic-policy-put` takes
`never`, `task` and `always` as the owner's choice for one app, and `default` to drop it. `traffic-capture` answers
what happens to one app now (`network.Capture`): the mode, whether it is the owner's own, the default, a state (`on`,
`window`, `owner-off`, `default-off`, `no-consent`, `restart`, `unsupported`) and the hosts the app pinned.
`traffic-capture-device` answers the same for the default on the phone (`on`, `default-off`, `restart`,
`unsupported`), which Settings › Network uses to prompt for a restart (with a Restart button) or
an image update. Existing setups, and after `traffic-ca-rotate`, decrypt apps without a choice only after
one restart; until then they also keep trusting the old CA as a system CA. `traffic-window-open` answers 409 for an
app without a choice of its own when the phone is in state `restart`.

`traffic-flows` takes `package`, `host`, `exit` (an exit id, `direct` or `block`), `rule` (a rule id), `after` and
`limit`; the filters combine with AND (`traffic.Ring.List`). A flow Popcan sent again for an agent or a skill carries
`replay` (DECISIONS 123). `traffic-flows-clear` also forgets what replaying the phone's flows needed.

`traffic-flow` returns the bodies decoded (`gzip`, `deflate`, `br`, `zstd` through `traffic/decode`, at most 4 MiB);
`binary` is set when a body is not UTF-8 text or its encoding cannot be undone.
