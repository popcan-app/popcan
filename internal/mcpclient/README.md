# mcpclient

MCP servers the owner adds so that agents in the owner's own chats can use their tools (DECISIONS 195). The official Go SDK's client over streamable HTTP; no stdio, no process is ever started.

## Guarantees

- Only the owner's panel session adds, changes or removes a server (`mcp-server-*`, `settings.write`). A bearer token goes to Stash as a private entry, is opened only to call that server and is never returned. OAuth is not offered yet.
- An address is `https`, or `http` only for a server marked `private`. `private` lets that server's own address be on the home network or this machine; nothing else is reached through it. Cloud metadata, link-local, multicast and unspecified addresses are refused for every server, also behind NAT64. The check runs on the address a connection is about to open, so DNS cannot get around it. No redirect is followed, no proxy setting is read, no cookie is sent.
- Every request opens a fresh session and closes it. The client offers no capability (no sampling, elicitation or roots), and the server's instructions are never read.
- A listing takes at most `MaxTools` (128) tools with names of `[A-Za-z0-9_-]{1,64}`, capped descriptions and schemas, in at most 4 MiB and 30 s. A call is capped at 30 s and 1 MiB. Answers are cleaned in `CleanTools` and `CleanResult` (SEC-2, fuzzed through `DecodeTools` and `DecodeResult`): text parts and text resources only, pictures, sound and blobs left out with a note, structured content as JSON when there is no text. Errors are fixed sentences of this package, never what a server said.
- `Hash` pins a tool's name, title, description and schema. The first listing that works is allowed as it is; a tool that is new or changed later is offered to nobody until the owner allows it again (`allow`), so a server cannot change what a tool claims after the owner said yes.
- Each tool has the owner's `enabled`, `mutates` (default on; Popcan cannot know) and `ask` (default on: every call waits for the owner in the Inbox).
- `Offers` are the tools of switched-on servers whose `reach` is `chat` or `both`, switched on and allowed. `runtime` is stored for skills but not used yet.
- `Run` checks every switched-on server every 30 minutes.

## Limits

16 servers, names of `[a-z][a-z0-9-]{0,11}`. Per run of an agent: 100 calls (`agent.MaxExternalCalls`), the daily budget checked before each.

Tests: `mcpclient_test.go` (a real SDK server on loopback: listing, calls, a refused token, rug pull, new tools, reach, private addresses, a flood, redirects), `FuzzDecodeTools`, `FuzzDecodeResult`.
