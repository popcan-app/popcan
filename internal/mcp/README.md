# mcp

The MCP endpoint at `/mcp`: streamable HTTP through the official Go SDK, stateless and JSON responses, serving the tools of `internal/toolbox`.

## Guarantees

- Every request needs `Authorization: Bearer <token>`: an API token (`pc_…`) with scope `mcp.use`, or the owner's session token. Missing or invalid tokens get 401 with `WWW-Authenticate`, tokens without `mcp.use` get 403, and cookies are ignored. A revoked token stops working on its next request because each request authenticates on its own (no MCP sessions are kept).
- The tools listed and callable are those the token's scopes allow; a tool outside them is unknown to that client.
- Tool failures come back as tool results with `isError` and a message from `toolbox.Message`; protocol errors only for unknown tools and malformed requests.
- Requests are capped at 10 MiB. When the `mcp.enabled` setting is off the endpoint answers 404.
- `OnCall` (wired to `usage.RecordClient`) sees the caller, tool name and whether it failed, never the arguments.

`RunHandler` serves one run of an external agent instead: `internal/agentcli/gateway` matches the run's token, the caller's `RunTools` decides what is listed and enforces every check, and tools that appear during the run are announced (`tools/list_changed`).
