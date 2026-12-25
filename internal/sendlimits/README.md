# sendlimits

Counts the SMS and mail that leave without the owner's yes, and says when the next one has to wait for them (DECISIONS 148). It knows neither mail nor numbers: both know only `Gate`.

- Limits are per channel and per window: 24 hours for the server, and also 7 days and 30 days for a task, all rolling. A missing limit is no limit, 0 always asks, the highest is 100000. An SMS counts 1, a mail counts its recipients, each address once.
- `Take` checks the limits of the server (`FromSettings`, the settings `agents.smsDay` and `agents.mailDay`, never empty) and of the task a message is sent for, and stores its place (`agent_sends`) in one step under one lock. Every limit has to have room, so the stricter one wins. Without room it answers the `askform.AskLimit` that stops the message and stores nothing. The longest window is checked first: while it is full, a shorter one that frees up lets nothing go. A limit of 0 comes before all others, since it never frees up.
- A place is taken before the message leaves and survives a restart. `Release` gives it back, for a message that certainly never left. One whose outcome nobody knows keeps it.
- When the clock goes back, a place from the future counts for one window from then on (`back_at`), so that a wrong clock neither gives a fresh allowance nor blocks for a year.
- If the count or the limits cannot be read, the message does not go.
- `SetTask` keeps a task's own limits (`task_send_limits`). `internal/tasks` decides who may set them. `TaskGone` keeps those of a deleted task for 31 days, because its runs and chats may still be sending. What it sent keeps counting towards the server's limits.
- `Usage` (`GET /api/v1/send-limits`, scope `settings.read`) is how much of each window is used, for the server or one task, and which messages of the task wait because of a limit.

`Gate` is what mail and numbers call before a message leaves (`Pass`) and after it (`Done`). `internal/app/sendgate.go` is the real one. It asks the owner's answer about sending first: with `ask` the message waits (`Pass.Ask`), and an "always" of the owner covers one skill and one recipient (`Pass.Grant`), still within the limits (DECISIONS 303). Both packages use `Closed`, a gate that lets nothing go without the owner, when none is given.

Nothing here sees what an agent sends by tapping in an app on the phone.

Fuzz target: `FuzzParse`.
