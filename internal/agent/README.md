# agent

The built-in agent: chats stored in SQLite, a provider interface, an Anthropic Messages API client over `net/http`, and a tool loop over the same `internal/toolbox` tools MCP serves.

## Guarantees

- A message is accepted only when `agent.enabled` is on, the owner gave consent (`agent.consent`, revocable at any time; checked before every message and every task run), a model connection with a key exists, and today's tokens are under `agent.dailyTokenBudget`. The budget is checked again before every model call, so a long loop stops when it runs out.
- Each run of the tool loop is one work (`Deps.Work`, `internal/work`): its first device call leases the display, app and keyboard it touches; a later call that needs more gives up everything and queues for the whole new set, and the lease ends with the loop or after 2 minutes without a device call.
- A chat has a report level (`observe`: `brief` by default, `full` or `none`), set through agent-chat-update; it is the default for the digest after each device action of its loops.
- The agent acts as caller `agent:builtin` with only the scopes the owner turned on for it. Tools outside them are neither offered to the model nor callable; nothing in model output, tool output or screen text widens them. Skill calls go through `skills.Authorize`, so only approved functions run. Anyone allowed to chat (`agent.chat`) drives the agent with those scopes, no more.
- One chat runs one loop at a time, at most four chats run at once, a loop stops after 32 model calls (120 once the chat used `skills_save`, `skills_check`, `skills_apply` or `runs_resume`: then it also lists the tools of the `skill` group; `SkillMode` reads it from the history, DECISIONS 87), each tool call has a 3 minute deadline, and `Cancel` stops a loop at the next await. A panic in a loop marks the chat failed instead of crashing the server; chats left running by a restart are marked failed on start.
- History is append-only and replayed unchanged, including provider blocks the server does not interpret (thinking, fallback), because the provider checks that earlier turns were not edited. A chat holds at most 600 messages and 24 MiB; at most 500 chats are kept and the oldest idle one goes first.
- Token usage goes to `internal/usage` per provider and model, and per chat or task. Errors shown to users are the fixed messages of this package; provider bodies and keys never reach errors or logs.
- `View` turns history into display items (you, agent, tool with status, a one-line summary and arguments capped at 2 KB). Model text is untrusted and shown as text only.

## Connections

A model connection is a name, a provider (Anthropic only for now), a model id, an optional server address and an API key; at most 16. The key lives in Stash as a private entry (no skill, agent or MCP client may read it), is never returned by the API, and is opened only to send a message or run `Test`; status checks do not open it. Exactly one connection is the default as long as any exists: the first one becomes it, and disconnecting the default promotes the oldest. A chat may pick another connection and a device (`agent-chat-update`, idle chats only); a chat whose connection is gone uses the default, and AI tasks always do. `Test` sends one fixed prompt, records its tokens and stores the result as one of this package's fixed messages. Disconnecting deletes the Stash entry. A key saved before connections existed becomes the first connection on start (`ImportLegacy`), and the old settings are removed.

## Rules and risky steps

The system prompt is Popcan's fixed rules, then the owner's rules (`agent.rules`, at most 4000 characters), then the picked device. `agent.askRisky` decides what happens when the model wants to control a device, fetch a web page, run code in the sandbox or run `terminal_run` while it may control devices: `inbox` and `push` post an approval to the Inbox and wait (push channels are not built, so both behave the same), `never` refuses. An approval that is denied, cannot be posted or is not answered within 10 minutes refuses the step; "always allow" covers that one tool. Only the owner's decision in the Inbox releases a step, never model output.

## Anthropic

`POST {base}/v1/messages` with `anthropic-version: 2026-10-21`, `x-api-key` from the connection's Stash entry, `max_tokens` 16000, automatic prompt caching (`cache_control` at the top level, with `ttl: "1h"` when `agent.cacheTtl` is `1h` and the default five minutes otherwise; usage records cache writes with that lifetime so their price is right) and, for models that support it, server-side refusal fallbacks (`fallbacks: "default"` with beta `server-side-fallback-2026-07-01`). No sampling parameters are sent. 401/403 map to `ErrAuth`, 429/5xx/529 are retried twice (honouring `retry-after` up to 30 s), other statuses map to `ErrRequest`; responses over 16 MiB are refused. `FuzzDecodeResponse` covers the response decoder.

## API

`agent.read`: `agent-status`, `agent-chats`, `agent-chat-get`, `agent-connections`. Owner session only: `agent-connection-create`, `agent-connection-delete`, `agent-connection-default`, `agent-connection-test`. `agent.chat`: `agent-chat-create`, `agent-chat-send`, `agent-chat-cancel`, `agent-chat-update`, `agent-chat-delete`. Tasks of kind `agent` run through `RunTask`, which creates a chat with source `task`. `internal/repair` creates chats with source `repair`: they list the `skill` group from the first step, may take 120 steps, and stop at `RepairTokens` (400k).
