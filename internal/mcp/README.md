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

- `ui://popcan/<name>` resources are the pages of `internal/cards`, `text/html;profile=mcp-app`, with a CSP that names no domain in both the list and the read. An unknown address is the protocol's "resource not found". They hold no data, and only a token that may call a tool with that card is served its page.
- A tool with a card carries `_meta.ui` with its `resourceUri` (and the deprecated `ui/resourceUri` for older hosts); its answer is the full text plus `structuredContent` and, for pictures, `_meta["app.popcan/images"]`, which is for the page and not for the model. `structuredContent` does reach the model in some clients (ChatGPT), so nothing secret goes there; a wallet card's data holds no code but a loyalty card's, and a run's picture is in `_meta`. A card with a `Brief` puts that in `structuredContent` and its full data in `_meta["app.popcan/card"]`.
- Cacheable answers (lists, resources) are `private`: they depend on the token and the client.
- Client support comes from the capabilities of the request itself (`SupportOf`), since no session remembers `initialize`. A client that lists its capabilities without the extension gets plain tools, no app-only ones and no `structuredContent`. A client on a protocol before 2026-07-28 cannot say, so it gets both: the text is complete and unknown metadata is ignored. Nothing that gives a right may follow from that guess.
- `ui://popcan/widget` and `ui://popcan/page` (DECISIONS 212) show a widget or a skill's page as it is now and read it again. A lite token is not offered their tools, so it is not served their pages either; a `dev` token sees them but its presses are refused, since only the owner's own session presses (DECISIONS 141). The diff and repair cards came with DECISIONS 209.
- `visibility` (`["app"]` for `toolbox.GroupCard`) is a hint to the host. What a caller may do is decided by its scopes in `toolbox.Box.Call`, whoever pressed the button.

`RunHandler` serves one run of an external agent instead: `internal/agentcli/gateway` matches the run's token, the caller's `RunTools` decides what is listed and enforces every check, and tools that appear during the run are announced (`tools/list_changed`). Its second result closes the run's sessions.

A token marked as autonomous makes its caller `Unattended` (it never waits for the owner), and `Config.Origin` gives tools the address the client used, for links such as `/sign-in/<id>` (DECISIONS 138).

A card that allows something (`toolbox.Card.Confirms`) gets its private part, with the one-time code, only when the request's capabilities list the extension or the owner marked the token (`auth.Principal.Cards`). For such a token the mark stands for the capabilities everywhere. The program that holds the token can read the code; DECISIONS 139 accepts that.

## Resources and prompts

For `dev` tokens (DECISIONS 155), from `toolbox`'s `ReadResource` and `Prompt`:

- `popcan://workspace/{+path}{?line}` is a file of the workspace on main, with Popcan's guides and types, a page from a line on; `popcan://runs/{run}/trace{?after}` is the trace of a run the token may read, with masked values. Each page names the address of the next one.
- `create-skill` and `fix-last-run` are the prompts.
- Lists go out in pages of 50. What the token's scopes do not allow is neither listed nor found; a lite token sees no resources but the pages of its cards, and no prompts.
- A read counts as a call in `OnCall`, with its kind and never its address.

## Lite tokens

A token in the mode `lite` (DECISIONS 145) gets `toolbox`'s lite tools and the functions of approved skills as tools of their own, listed anew for every request. A tool it is not offered is "unknown tool", the same as one that does not exist.

`tools/list_changed` goes to clients that hold a stream open (`live.go`): `subscriptions/listen` on protocol 2026-07-28, the GET stream on older ones. The list is compared every `Config.Poll` (5 s). A token has at most 4 streams, the server 32, and a stream ends once its token is revoked or `Config.Stop` is done. GET stays 405 for `dev` tokens.

A voice assistant that speaks MCP (Home Assistant, smart speakers) uses a lite token; [ACCESSIBILITY-GUIDE.md](../../docs/ACCESSIBILITY-GUIDE.md) shows the owner how.

## Services

`ServiceHandler` serves `/mcp/{service}` (DECISIONS 277). `ServiceConfig.Open` turns a service's name and a key into an `Opened`, which lists the tools and runs them; every wrong key gets the same 401. It is stateless as well, takes bodies up to 256 KiB, has no cards, resources or prompts, and answers 404 while `mcp.enabled` is off.
