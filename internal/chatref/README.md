# chatref

The agent chat a piece of work belongs to, carried in a `context.Context`. `internal/agent` sets it (`With`) for every tool call of a chat's run, the built-in loop and external agents alike; the Inbox reads it (`From`, `Chat`) so approvals and questions asked during that call carry the chat and show in it. A leaf package so that `inbox`, `app` and `agent` share it without an import cycle. The agent name is display text only (the name of the chat's connection on cards). The chat id is a display link too, with one exception: it scopes `ask_owner` answers to the chat that asked, so another chat gets no answer (DECISIONS 97).

`Client` is the API token that opened the chat with `agent_chat`, empty for the owner's chats. It can only take rights away: what carries it waits for the owner (DECISIONS 145).

`Event` is the kind of event a hook started the chat on, empty elsewhere and in repairs. It can only take rights away too: payments, sends, deletes and changes of skills asked for there wait for the owner (DECISIONS 151).

`Assist` marks an assist chat (DECISIONS 188). It can only take rights away too: every risky step of such a chat waits for the owner, drafts are reviewed and no approval can be granted for always.

`Source` is what opened the chat (`owner`, `task`, `repair`, …) and is shown with a note the chat keeps. `Outside` is the kind of event behind the chat, a repair included. It can only take rights away: notes written there are marked as untrusted and replace no trusted note (DECISIONS 311).
