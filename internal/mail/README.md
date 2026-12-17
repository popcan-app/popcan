# mail

The Mail section: mailboxes, the mail Popcan keeps a copy of, replies, aliases, blocked senders and what agents may do with mail. Served under `/api/v1/mail`; inbound webhooks under `/api/v1/hooks/mail/{hook}`; inbound SMTP through `internal/smtpin` (`Accept` and `Deliver` make the service its sink).

## Mailboxes

Two kinds:

- `imap`: Popcan pulls new mail from the folders chosen for the mailbox (default `INBOX`; `mail-accounts-folders` lists the server's folders through `mailbox.Lister`, `mail-accounts-folders-update` picks at most 20). Each folder lands in one of Popcan's folders by its special-use role: Sent to `sent`, Archive and All Mail to `archive`, Trash and Junk to `trash`, everything else to `inbox`. Mail is checked every 5 or 15 minutes (`mail.checkEvery`) and on "Check now", through `mailbox.Fetcher`. The first sync of a folder takes its newest 50 messages; later syncs take everything above the last UID, 50 per round, at most 4 rounds per folder. With `mail.checkEvery` = `push` and a `mailbox.Watcher` wired, each enabled IMAP mailbox also keeps an IDLE watch on the folder that lands in `inbox` and syncs when the server reports a change; a dropped watch is retried with backoff from 30 seconds to 10 minutes, and the 15-minute check keeps running as a fallback. Mail is never marked read on the server. A failed sync records a code on the mailbox (`auth`, `connect`, `server`, `secret`, `invalid`) and the panel shows it. `SyncMailboxes(ids, every)` syncs only the named IMAP mailboxes (all when none are named) last synced at least `every` ago; signals use it to check every 10 seconds while a work waits for a code by mail.
- `webhook`: a provider POSTs each message to the mailbox's hook URL (`/api/v1/hooks/mail/<43-character random id>`). Formats: `raw` (the body is the RFC 5322 message: a Cloudflare Email Worker, an MTA pipe), `mailgun` (signed; the signing key is required), `sendgrid` (Inbound Parse, raw MIME), `postmark` (inbound JSON), `mailjet` (Parse API JSON) and `brevo` (inbound JSON, up to 20 messages per request). Only Mailgun signs; for the others the unguessable URL is the credential, as their docs suggest. Answers: 200 stored or duplicate, 401 bad signature, 404 unknown or disabled hook, 406 unreadable message, 413 over 8.5 MiB.

Either kind may have an outgoing server (`smtp`), which turns on Reply and Write. Passwords and the Mailgun signing key are kept in Stash through `secrets.Store` (sealed at rest, visible and rotatable in Stash, read as "Mail"); the database holds only their ids. Updating a mailbox with an empty password keeps the stored one. Removing a mailbox removes its mail and its Stash entries. Changing the IMAP host or user restarts the sync of every folder; changing the chosen folders keeps the cursors of the folders that stay. At most 20 mailboxes.

`mail-accounts-identity` sets the display name on sent mail, the signature and up to 20 send-as addresses; a send picks its From among the mailbox address and these, nothing else.

`OnNew` is told about every message stored in a folder other than `sent`, once per message whatever the source (IMAP, push, webhook, SMTP): its id, mailbox, sender, recipient addresses (lower-cased, from the SMTP envelope, Delivered-To, To and Cc), subject, the first 2000 characters of text, the code, the lure hint and the HTML links. A duplicate that is dropped is not reported.

## Inbound SMTP

When `mail.smtpListen` is set, `internal/smtpin` listens there. A recipient is accepted when it is the address of an enabled webhook mailbox, or when its domain is one of the alias domains (`mail.aliasDomains`); alias mail lands in the alias mailbox (`mail.aliasMailbox`), else the first enabled webhook mailbox, else the first enabled IMAP mailbox. Any other recipient is refused (`550`), so the listener never relays. Unreadable or oversized messages are refused permanently; other failures ask the sender to retry.

## Messages

Each message is parsed by `mailparse` (the untrusted-content boundary) and stored with a plain-text body (64 Ki runes), sender, recipients, subject, Message-Id, In-Reply-To and References, a one-time code (`msgscan.Code`), a phishing hint (`msgscan.Lure`) and a receipt flag over the subject and the first 2000 runes, and the remote images of its HTML part (at most 20). The original is kept when it is at most 2 MiB ("Show original" downloads it as `text/plain`, never rendered). HTML is never rendered: the panel shows the text. Duplicates (same Message-Id in the same mailbox; a SHA-256 of the original when there is none) are dropped, so a replayed webhook, a re-synced folder or a message seen in two synced folders stores nothing, and the alias, leak and blocked counters move only for the copy that is stored (a mail dropped for a turned-off alias is counted once per Message-Id among the last 1024 drops). Folders are Popcan's own (`inbox`, `archive`, `trash`, `sent`) and do not move mail on the server. Deleting moves to Trash first, then deletes. At most 50 000 messages; Trash and then the oldest go first. `mail.keep` (30 or 90 days, or all) removes older mail on the sweep, which also drops day counters older than 31 days and finished send requests older than 30 days. Lists are newest first with keyset cursors; search matches sender, subject and the start of the body.

Remote images are never loaded by the browser. `mail-messages-image` (owner session only) fetches one image of a stored message through the server's guarded fetcher (`agenttools/fetch`: public addresses only, checked after DNS resolution, at most 3 redirects, 15 seconds, 2 MiB) and serves it only when its bytes sniff as an image, with `nosniff`, a sandbox CSP and `no-store`. `imagesAllowed` on a message tells the panel whether to load them without asking, from `mail.remoteImages`: never, only for senders in Contacts, or always. Tracking pixels (width or height 0 or 1) are not listed.

## Aliases and blocked senders

An alias is an address at one of the alias domains, named by `mail.aliasNaming` (`site`, `words` or `letters`; at most 1000 aliases). Mail to an alias is tagged with it, counted and lands in the alias mailbox. The first sender's registrable domain becomes the alias's site domain; mail from another site marks the message as a leak and records the sender's domain (at most 100 per alias). `mail.aliasLeaks` decides what happens then: `ask` (the panel offers to turn the alias off), `auto` (the alias is turned off at once) or `never`. Mail to a turned-off alias is dropped and counted. Mail from a blocked sender (an address or `@domain`, at most 1000) goes to Trash and is counted. The owner's session manages aliases and blocked senders; an API token may only create an alias (`mail-aliases-create`, recorded with the token's name).

## Sending

`mail-send` (owner session only) builds a `text/plain` UTF-8 message (quoted-printable) with From (display name and the chosen address of the mailbox), To, Cc (at most 50 recipients in all, each checked so no header or SMTP command can be smuggled), Subject, Date, a new Message-Id at the mailbox's domain and the signature after `-- `. A reply (`replyTo`: a stored message id) sets In-Reply-To to that message's Message-Id and References to its References plus that id (the last 20). The sent message is stored in `sent`.

## What agents may do

An API token is an agent; the owner's session is not. The `mail.agent*`, `mail.aliasLeaks` and `mail.remoteImages` settings can be changed only from the owner's session.

- `mail.agentRead`: `nothing` (lists and messages are refused), `codes` (only messages with a one-time code or a receipt) or `all`. `mail.agentMailboxes` limits every read to the listed mailboxes (all when empty); a message outside them answers `404`.
- `mail.agentSend`: `auto` (the default), `never`, `ask` or `replies`. Under `auto` a message goes out without asking when `Options.Auto` says so (the run was agreed to, or `approvals.auto` is on) and `Options.Gate` has a place for it in the owner's limits, where it counts its To and Cc recipients (DECISIONS 148). Otherwise `mail-agent-send` stores the draft and puts an approval in the owner's Inbox naming the agent, the sending mailbox and every recipient, with the limit that stopped it when there is one (the answer's `note` says it too); the mail is sent only if the owner allows it, and the request then reads `sent`, `denied` or `failed`. Under `replies` the request must name a message the agent may read in the same mailbox, and every To and Cc must be a party of that message (its sender, Reply-To, To or Cc); anything else is `403` before any approval is asked. At most 50 requests wait at once; a token sees only its own requests.
- `mail.agentCodes`: whether agents may read `codes-list` (see `internal/codes`) and use signals (`internal/signals`); `AgentMailboxes` is the `mail.agentMailboxes` list signals apply.

`AccountsAs`, `MessagesAs` and `MessageAs` apply the view of the principal in the context (skills use them through `internal/app`); a context with no principal is treated as an agent.

Logs carry mailbox ids, counts and error codes only (SEC-3).
