# mail

The Mail section: mailboxes, the mail Popcan keeps a copy of, replies. Served under `/api/v1/mail`; inbound webhooks under `/api/v1/hooks/mail/{hook}`.

## Mailboxes

Two kinds:

- `imap`: Popcan pulls new mail from one folder (default `INBOX`) every 5 minutes, and on "Check now", through `mailbox.Fetcher`. The first sync takes the newest 50 messages; later syncs take everything above the last UID, 50 per round, at most 4 rounds per sync. Mail is never marked read on the server. A failed sync records a code on the mailbox (`auth`, `connect`, `server`, `secret`, `invalid`) and the panel shows it.
- `webhook`: a provider POSTs each message to the mailbox's hook URL (`/api/v1/hooks/mail/<43-character random id>`). Formats: `raw` (the body is the RFC 5322 message: a Cloudflare Email Worker, an MTA pipe), `mailgun` (signed; the signing key is required), `sendgrid` (Inbound Parse, raw MIME), `postmark` (inbound JSON). SendGrid and Postmark do not sign; the unguessable URL is the credential, as their docs suggest. Answers: 200 stored or duplicate, 401 bad signature, 404 unknown or disabled hook, 406 unreadable message, 413 over 8.5 MiB.

Either kind may have an outgoing server (`smtp`), which turns on Reply and Write. Passwords and the Mailgun signing key are kept in Stash through `secrets.Store` (sealed at rest, visible and rotatable in Stash, read as "Mail"); the database holds only their ids. Updating a mailbox with an empty password keeps the stored one. Removing a mailbox removes its mail and its Stash entries. Changing the IMAP host, user or folder restarts its sync. At most 20 mailboxes.

## Messages

Each message is parsed by `mailparse` (the untrusted-content boundary) and stored with a plain-text body (64 Ki runes), sender, recipients, subject, Message-Id, In-Reply-To and References, a one-time code (`msgscan.Code`) and a phishing hint (`msgscan.Lure`) over the subject and the first 2000 runes. The original is kept when it is at most 2 MiB ("Show original" downloads it as `text/plain`, never rendered). HTML is never rendered: the panel shows the text. Duplicates (same Message-Id in the same mailbox; a SHA-256 of the original when there is none) are dropped, so a replayed webhook or a re-synced folder stores nothing. Folders are Popcan's own (`inbox`, `archive`, `trash`, `sent`) and do not move mail on the server. Deleting moves to Trash first, then deletes. At most 50 000 messages; Trash and then the oldest go first. Lists are newest first with keyset cursors; search matches sender, subject and the start of the body.

## Sending

`mail-send` builds a `text/plain` UTF-8 message (quoted-printable) with From (display name and address of the mailbox), To, Cc (at most 50 recipients in all, each checked so no header or SMTP command can be smuggled), Subject, Date, a new Message-Id at the mailbox's domain and the signature after `-- `. A reply (`replyTo`: a stored message id) sets In-Reply-To to that message's Message-Id and References to its References plus that id (the last 20). The sent message is stored in `sent`. Only the owner's session sends or changes mailboxes; API tokens with `mail.read` / `mail.write` read, sort and sync (SEC-12: agents never send mail on their own).

Logs carry mailbox ids, counts and error codes only (SEC-3).
