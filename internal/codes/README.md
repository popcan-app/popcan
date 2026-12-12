# codes

One-time codes from every source in one list: sign-in codes found in mail and SMS (read from the `mail_messages` and SMS tables, already detected by `internal/msgscan`) and codes found in device notifications (stored here in the `codes` table). Serves `GET /api/v1/codes` (`codes-list`).

- `FromNotification` cleans the title and body through `internal/textcap` (4000 bytes), looks for a code with `msgscan.Code` and stores it with a ten-minute lifetime (`TTL`). The same device, notification key and code are stored once. At most 2000 stored codes; when full, expired ones are pruned first and new codes are dropped if it stays full.
- `List` returns at most 50 codes, newest first, only those not expired: mail and SMS codes count their lifetime from when the message arrived. Each carries `remainingSeconds` and `totalSeconds` for a countdown.
- Access comes from `Options.Access` (Mail's `CodeAccess`): an owner session sees every code. An agent token gets `403` when the `mail.agentCodes` setting is off (it is on by default, DECISIONS 104), and then sees mail codes only from the mailboxes listed in `mail.agentMailboxes` (all when empty). SMS codes reach a token only when it also holds `numbers.read`, and notification codes only when it also holds `inbox.read`; the mailbox list never widens either.
- `Run` sweeps expired stored codes on a ticker; the clock is injected (`Now`).
- Logs carry the source and device id, never the code or the sender.
