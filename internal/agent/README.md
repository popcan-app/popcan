# agent

The built-in agent: chats stored in SQLite, a provider interface, an Anthropic Messages API client over `net/http`, and a tool loop over the same `internal/toolbox` tools MCP serves.

## Guarantees

- A message is accepted only when `agent.enabled` is on, the owner gave consent (`agent.consent`, revocable at any time; checked before every message and every task run), a provider is configured, and today's tokens are under `agent.dailyTokenBudget`. The budget is checked again before every model call, so a long loop stops when it runs out.
- The agent acts as caller `agent:builtin` with only the scopes the owner turned on for it. Tools outside them are neither offered to the model nor callable; nothing in model output, tool output or screen text widens them. Skill calls go through `skills.Authorize`, so only approved functions run. Anyone allowed to chat (`agent.chat`) drives the agent with those scopes, no more.
- One chat runs one loop at a time, at most four chats run at once, a loop stops after 32 model calls, each tool call has a 3 minute deadline, and `Cancel` stops a loop at the next await. A panic in a loop marks the chat failed instead of crashing the server; chats left running by a restart are marked failed on start.
- History is append-only and replayed unchanged, including provider blocks the server does not interpret (thinking, fallback), because the provider checks that earlier turns were not edited. A chat holds at most 600 messages and 24 MiB; at most 500 chats are kept and the oldest idle one goes first.
- Token usage goes to `internal/usage` per provider and model, and per chat or task. Errors shown to users are the fixed messages of this package; provider bodies and keys never reach errors or logs.
- `View` turns history into display items (you, agent, tool with status, a one-line summary and arguments capped at 2 KB). Model text is untrusted and shown as text only.

## Anthropic

`POST {base}/v1/messages` with `anthropic-version: 2026-10-21`, `x-api-key` from the secret setting `agent.apiKey`, `max_tokens` 16000, automatic prompt caching (`cache_control` at the top level, with `ttl: "1h"` when `agent.cacheTtl` is `1h` and the default five minutes otherwise; usage records cache writes with that lifetime so their price is right) and, for models that support it, server-side refusal fallbacks (`fallbacks: "default"` with beta `server-side-fallback-2026-07-01`). No sampling parameters are sent. 401/403 map to `ErrAuth`, 429/5xx/529 are retried twice (honouring `retry-after` up to 30 s), other statuses map to `ErrRequest`; responses over 16 MiB are refused. `FuzzDecodeResponse` covers the response decoder.

## API

`agent.read`: `agent-status`, `agent-chats`, `agent-chat-get`. `agent.chat`: `agent-chat-create`, `agent-chat-send`, `agent-chat-cancel`, `agent-chat-delete`. Tasks of kind `agent` run through `RunTask`, which creates a chat with source `task`.
