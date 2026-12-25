# mail

The Mail section: mailboxes, the text of the mail they got, and what agents may do with mail. Served under `/api/v1/mail`. Popcan reads mail and never changes it in the mailbox: nothing is marked read, moved, deleted or answered there (DECISIONS 307).

## Mailboxes

A mailbox is an IMAP account. Popcan reads `INBOX` and the server's Junk folder and nothing else. Junk is found by its special-use role through `mailbox.Lister`, looked for once a day until it is there; its messages carry `junk`. Mail is checked every 5 minutes and on "Check now", through `mailbox.Fetcher`. The first sync of a folder takes its newest 50 messages; later syncs take everything above the last UID, 50 per round, at most 4 rounds per folder.

`SyncMailboxes(ids, every)` syncs only the named mailboxes (all when none are named) last synced at least `every` ago; signals use it to check every 10 seconds while a work waits for a code by mail.

`mail-accounts-create` and `mail-accounts-update` sign in to the incoming server first (`Check`, 30 seconds) and save nothing when that fails: 422 with the code `auth`, `connect`, `server`, `secret` or `invalid`. A mailbox that is off, and a change that leaves the connection and the password alone, are not tried. The outgoing server is not tried.

A failed sync records a code on the mailbox (`auth`, `connect`, `server`, `secret`, `invalid`, `storage`) and the panel shows it. A message that cannot be stored stops its folder there (`storage`) and the next pass starts at it again; only a message that cannot be parsed is passed over. A failed sign-in or connection ends the pass; a Junk folder the server no longer has does not.

A mailbox may have an outgoing server (`smtp`) and a display name; then agents and skills can send from its address. Passwords are kept in Stash through `secrets.Store` (sealed at rest, visible and rotatable in Stash, read as "Mail"); the database holds only their ids. Updating a mailbox with an empty password keeps the stored one. A changed address is remembered, so that removing the mailbox also clears the requests sent from it. Removing a mailbox removes its mail and its Stash entries. Changing the IMAP host or user restarts the sync of both folders. At most 20 mailboxes.

`OnNew` is told about every message stored, once: its id, mailbox, sender, recipient addresses (lower-cased, from Delivered-To, To and Cc), subject, the first 2000 characters of text, the code, the lure hint, the HTML links, when the sender says it was written, when the mail server took it and whether it is junk.

## Messages

Each message is parsed by `mailparse` (the untrusted-content boundary) and stored with a plain-text body (64 Ki runes), sender, recipients, subject, Message-Id and References, a one-time code (`msgscan.Code`), a phishing hint (`msgscan.Lure`: a link and words common in scams; `lure` is `words` then, and `strong` when the mail server also took the mail for junk) and the one link that signs in or confirms (`msgscan.BestLink`). The original, its HTML and its images are not kept. Duplicates (same Message-Id in the same mailbox; a SHA-256 of the original when there is none) are dropped.

Text is kept for 90 days (`Keep`), at most 50 000 messages, the oldest go first. The sweep also drops finished send requests older than 30 days. Lists are newest first with keyset cursors; search matches sender, subject, the addresses it came to (Delivered-To, To, Cc; the first 1000 characters) and the start of the body. An agent's search looks in a copy without codes, addresses of links and Delivered-To (`agent_search`), so guessing a code finds nothing.

`mail-messages-open-link` (owner session only) opens the stored link on the phone through `OnLink` (`linkopen.Opener.OpenFor`): `https` only and no private address. The server never fetches the link, because that could use it up. The API names only its site. A link that was not opened answers 409 `link-refused` or 503 `phone`.

Aliases are made by a service of the owner's (`internal/aliases`); their mail is mail like any other here. A message to one that Popcan made names it and its site in `alias`, for the owner only.

## Sending

`Send` builds a `text/plain` UTF-8 message (quoted-printable) from the mailbox's address with To, Cc (at most 50 recipients in all, an address named twice written to once, each checked so no header or SMTP command can be smuggled), Subject, Date and a new Message-Id at the mailbox's domain. A reply (`replyTo`: a stored message id) sets In-Reply-To and References (the last 20). The panel does not write mail, and no copy of a sent message is kept.

## What agents may do

An API token is an agent; the owner's session is not. The `agents.*` settings and which mailboxes agents may see can be changed only from the owner's session.

- `agents.read` (`internal/agentpolicy`): `nothing` (lists and messages are refused, and `codes-list` and signals too), `codes` (only messages with a one-time code) or `all`. Every read, codes and signals included, is limited to the mailboxes whose `agents` is `yes`; a message outside them answers `404`. A new mailbox is `new` and hidden until the owner answers, in `mail-accounts-create`, `mail-accounts-update` or for all present ones with `mail-accounts-agents` (`every`, `none`, `some`). Removing a mailbox takes its answer with it and shows agents nothing more.
- `agents.send`: `never`, `ask` or `limit`. `Options.Gate` decides whether a message goes out now, within the owner's limits, where it counts its To and Cc recipients (DECISIONS 148 and 303). Otherwise `RequestSend` (`mail-agent-send`, the tool `mail_send`, skills) stores the draft and puts an approval in the owner's Inbox naming the agent, the sending mailbox and every recipient, with the limit that stopped it when there is one (the answer's `note` says it too); the mail is sent only if the owner allows it, and the request then reads `sent`, `denied`, `failed` or `unsure`, when the mail server did not confirm it. The row says `unsure` while the mail is on its way, so a stop of the server leaves that and not `sent`. The next server asks `Untold` for allowed mails whose request has no result, before anything can send, and `internal/app` puts it there and tells the owner; one that had not left yet is `failed` and is not sent any more. A mail that fails after a yes also puts a message in Inbox (`internal/app/comms.go`), which says so when it may have left. At most 50 requests wait at once; a token sees only its own requests, and the approval in the Inbox shows a token its recipients, subject and text only with `agents.read` at `all`.

What an agent reads has its codes replaced by `<code N>` and its links by their site. Codes and links reach a task through signals. `WaitAs(filter, timeout)` waits at most 3 minutes for a mail that arrived after `Since` (from now on when it is not set) and checks the caller's mailboxes every 10 seconds meanwhile.

`AccountsAs`, `MessagesAs` and `MessageAs` apply the view of the principal in the context (skills use them through `internal/app`); a context with no principal is treated as an agent.

Logs carry mailbox ids, counts and error codes only (SEC-3).
