# trafficapi

HTTP operations behind the Internet page: per-app decrypt policies and consent, task windows, recent flows with their
captured bodies, pinned hosts, and the device's interception CA.

`traffic-flows` takes `package`, `host`, `exit` (an exit id, `direct` or `block`), `rule` (a rule id), `after` and
`limit`; the filters combine with AND (`traffic.Ring.List`).
