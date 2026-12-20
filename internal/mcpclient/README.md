# mcpclient

MCP servers the owner adds so that agents in the owner's own chats can use their tools (DECISIONS 195). The official Go SDK's client over streamable HTTP; no stdio, no process is ever started.

## Guarantees

- Only the owner's panel session lists, adds, changes or removes a server (`mcp-server*`); a token with `settings.read` or `settings.write` gets 403, since an address may hold a secret. A bearer token goes to Stash as a private entry, is opened only to call that server and is never returned. OAuth is not offered yet.
- An address is `https`, or `http` only for a server marked `private`. `private` lets that server's own address be on the home network or this machine; nothing else is reached through it. Cloud metadata, link-local, multicast and unspecified addresses are refused for every server, also behind NAT64. The check runs on the address a connection is about to open, so DNS cannot get around it. No redirect is followed, no proxy setting is read, no cookie is sent.
- Every request opens a fresh session and closes it. The client offers no capability (no sampling, elicitation or roots), and the server's instructions are never read.
- A listing takes at most `MaxTools` (128) tools with names of `[A-Za-z0-9_-]{1,64}`, capped descriptions and schemas, in at most 4 MiB for the whole listing, every page and the handshake together, and 30 s. A call is capped at 30 s and 1 MiB. Answers are cleaned in `CleanTools` and `CleanResult` (SEC-2, fuzzed through `DecodeTools` and `DecodeResult`): text parts and text resources only, pictures, sound and blobs left out with a note, structured content as JSON when there is no text. Errors are fixed sentences of this package, never what a server said; a refused token is told by the HTTP status (401 or 403) alone. A failed check is stored as a code (`address`, `url`, `reach`, `auth`, `too-large`, `answer`, `timeout`, `failed`) the panel names in its own words.
- `Hash` pins a tool's name, title, description and schema, and the panel shows all four. Only the listing made while the owner adds the server is allowed as it is; a tool that is new or changed later, also in a first listing that works only later, is offered to nobody until the owner allows it (`allow` with the `hash` of the version the panel showed; another version gets `ErrChanged`), so a server cannot change what a tool claims after the owner said yes.
- Each tool has the owner's `enabled`, `mutates` (default on; Popcan cannot know) and `ask` (default on: every call waits for the owner in the Inbox, past the automatic approvals and any standing grant).
- `Offers` are the tools of switched-on servers, switched on and allowed, at most `MaxOffered` (32) tools and `MaxOfferedBytes` (64 KiB of descriptions and schemas) across all servers, by server and tool name; `offered` tells the panel which ones chats get. A new server's `reach` is `chat` only: skills cannot call a server until `mcp.call` lands (T14).
- `Run` checks every switched-on server every 30 minutes.

## Limits

16 servers, names of `[a-z][a-z0-9-]{0,11}`. Per run of an agent: 100 calls (`agent.MaxExternalCalls`), the daily budget checked before each.

Tests: `mcpclient_test.go` and `review_test.go` (a real SDK server on loopback: listing, calls, a refused token, rug pull, new tools, a late first listing, allowing only the version shown, reach, private addresses, a flood, a paged listing past the cap, a result at the cap, the offer limit), `api_test.go` (owner only), `FuzzDecodeTools`, `FuzzDecodeResult`.
