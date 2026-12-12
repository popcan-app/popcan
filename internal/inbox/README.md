# inbox

The owner's inbox: approvals for risky agent steps, questions agents ask, notifications from devices, and plain messages. Stored in SQLite (`inbox_items`, `inbox_mutes`, `inbox_grants`), served under `/api/v1/inbox`.

## Producers

- `RequestApproval` (agent platform): creates a pending approval with a TTL (default 10 min, at most 24 h) and a random nonce. When a standing grant (`GrantKey`, created by "allow always") exists, it returns `AllowAlways` at once without creating an item.
- Both take the agent chat that asks (`Chat`), or the chat of the context (`internal/chatref`) when empty; `PendingForChat` lists a chat's pending ones, oldest first (at most 20), for the chat view, and `SetChat` links an item to a chat that started after it (a repair the owner agreed to; only while it has none). A change card also names its skill (`Skill`). Chat and skill are display links and decide nothing (DECISIONS 97).
- `Withdraw` expires a pending approval or question whose asker stopped waiting and reports `expired` to its callback.
- `Ask`: a question with up to 8 options (and optionally free text) and optional `Details` (a skill change card's patch; not with free text). `Question(id, asker, ref)` reads its status and answer back, only for the asker and ref that put it (`ask_owner` polls it).
- `Notify` (devices, wired in `internal/app/bridge.go`): a notification from an app on a device; dropped when the sender or the device is muted. A notification with the same device and key as an item not yet done updates that item instead of adding one: the device's conversation (MessagingStyle messages, own messages without a sender are `out`) replaces the thread; without one, a reply notification appends its new body as an incoming message. When the newest message is incoming the item moves to the top and becomes unread and waiting for a reply again; an echo of the owner's own reply changes neither. A reply notification without a conversation starts its thread with its body.
- `Post`: a message or info item. It takes the chat like approvals do (given or from the context) and an optional `TaskID`, the scheduled task a notice is about (`taskId`, migration 00265, a display link like the chat).

Answers flow back through `Callback`s registered per asker with `OnResolved`; the callback receives the item id, the asker's own `Ref`, the decision (`allow-once`, `allow-always`, `deny`, `answered`, `expired`) and the answer. `Run`/`Sweep` expire pending items and report `expired` (treat it as deny). Reply and action buttons of notifications go to the `Devices` interface (the fleet's device API: `notifications.action`, with the reply text as the remote input); while it is nil or the device does not answer they answer 503 (`ErrUnavailable`). A reply is added to the thread and an action marks the item read only after the device accepted it. `FakeDevices` records calls for tests.

## Guarantees

- Only the owner's own session answers approvals and questions, replies or runs notification actions; API tokens (MCP clients, scripts, the agent) get 403 (SEC-12). The check runs before anything is recorded.
- An answer is committed with one conditional update: the item must be pending, of the right kind, unexpired, and the request must carry the nonce the panel was shown (SEC-6); a replay, a wrong nonce or a late answer is a 409 and records nothing. `allow-always` needs a grant key and records the grant only after the answer was committed. Callbacks run after the commit.
- Approvals and questions cannot be muted or dismissed while pending.
- Limits: 5000 items (oldest answered or done ones pruned first), 200 pending requests at once (`ErrFull`), title 200 runes, body 4000, details 8000, 8 options, 4 actions, 50 thread messages of 2000 runes; control characters are dropped. Text is display-only and never feeds a decision.
- Lists are newest first (`created_at`, then id, descending) with keyset cursors and at most 200 items per page. Logs carry item ids and asker names only.
