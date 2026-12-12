# chatref

The agent chat a piece of work belongs to, carried in a `context.Context`. `internal/agent` sets it (`With`) for every tool call of a chat's run, the built-in loop and external agents alike; the Inbox reads it (`From`, `Chat`) so approvals and questions asked during that call carry the chat and show in it. A leaf package so that `inbox`, `app` and `agent` share it without an import cycle. The agent name is display text only (the name of the chat's connection on cards); nothing is decided on either value.
