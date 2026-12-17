# fake

An external agent for tests: `Adapter` with a JSON line protocol, and `Runtime` that keeps containers in memory and plays every run with a Go function. The function talks to the real gateway over MCP, so tests cover the token, the tools, approvals and leases without Docker. `Disk` is `/workspace` with the owners of its files; `Broken` cuts the archives the server gets.
