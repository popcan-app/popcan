# mcp

The MCP endpoint at `/mcp`: streamable HTTP through the official Go SDK, stateless and JSON responses, serving the tools of `internal/toolbox`.

## Guarantees

- Every request needs `Authorization: Bearer <token>`: an API token (`pc_…`) with scope `mcp.use`, or the owner's session token. Missing or invalid tokens get 401 with `WWW-Authenticate`, tokens without `mcp.use` get 403, and cookies are ignored. A revoked token stops working on its next request because each request authenticates on its own (no MCP sessions are kept).
- The tools listed and callable are those the token's scopes allow; a tool outside them is unknown to that client.
- Tool failures come back as tool results with `isError` and a message from `toolbox.Message`; protocol errors only for unknown tools and malformed requests.
- Requests are capped at 10 MiB. When the `mcp.enabled` setting is off the endpoint answers 404.
- `OnCall` (wired to `usage.RecordClient`) sees the caller, tool name and whether it failed, never the arguments.

## Cards

MCP Apps (extension `io.modelcontextprotocol/ui`, specification 2026-01-26; DECISIONS 137):

- `ui://popcan/<name>` resources are the pages of `internal/cards`, `text/html;profile=mcp-app`, with a CSP that names no domain in both the list and the read. An unknown address is the protocol's "resource not found". Anyone with `mcp.use` reads them, since they hold no data.
- A tool with a card carries `_meta.ui` with its `resourceUri`; its answer is the full text plus `structuredContent` and, for pictures, `_meta["app.popcan/images"]`, which is for the page and not for the model.
- Client support comes from the capabilities of the request itself (`SupportOf`), since no session remembers `initialize`. A client that lists its capabilities without the extension gets plain tools, no app-only ones and no `structuredContent`. A client on a protocol before 2026-07-28 cannot say, so it gets both: the text is complete and unknown metadata is ignored. Nothing that gives a right may follow from that guess.
- `visibility` (`["app"]` for `toolbox.GroupCard`) is a hint to the host. What a caller may do is decided by its scopes in `toolbox.Box.Call`, whoever pressed the button.

`RunHandler` serves one run of an external agent instead: `internal/agentcli/gateway` matches the run's token, the caller's `RunTools` decides what is listed and enforces every check, and tools that appear during the run are announced (`tools/list_changed`).
