# numbers

The Numbers section: provider accounts, their lines (phone numbers), SMS conversations and the call log. Served under `/api/v1/numbers`; provider webhooks under `/api/v1/hooks/numbers/{hook}` (GET and POST).

## Services and lines

Connecting a provider (`zadarma`, `twilio`, `telnyx`; see `internal/telephony/*` for which credential is which) checks the credentials by listing the account's numbers, then keeps the secret in Stash through `secrets.Store` (read as "Numbers") and imports every number as a line (at most 200 lines in all). "Refresh" re-checks the credentials and imports new numbers; a failure is recorded as `auth`, `connect`, `provider` or `secret`. Lines can be renamed, recoloured and turned off; a turned-off line takes no SMS and sends none. Disconnecting removes the account's lines, conversations and its Stash entry. At most 20 accounts.

## Receiving SMS

- Webhooks: each account has its own hook URL with a 43-character random id. The adapter checks the provider's signature before anything is read (Zadarma HMAC-SHA1, Twilio HMAC-SHA1 over the public URL, Telnyx Ed25519 with a 5-minute window) and answers in the provider's format. Twilio signs the URL it called, so Popcan rebuilds it from the `server.origin` setting (or the request's host); set `server.origin` to the public address (the relay or your own domain) when Twilio is used. Answers: 401 bad signature, 404 unknown hook, 400 malformed, 413 over 256 KiB.
- Polling: providers that list received messages (Twilio) are polled every 2 minutes per SMS line, from a day before the last poll, so a server with no public URL still receives SMS.
- A message to a number that is not one of the account's enabled lines is acknowledged and dropped. Messages from blocked numbers are dropped. Duplicates (same provider message id in a conversation; for Zadarma a hash of the signed payload) are stored once, so a hook and a poll of the same SMS, or a replayed hook, add nothing.
- Each inbound text gets `msgscan.Code` and `msgscan.Lure`; conversations carry "has a code" and "looks like phishing". Both are display hints only (SEC-9, SEC-12).

## Conversations and sending

A conversation is one line and one other number. Lists are newest first with keyset cursors; a conversation returns its latest 200 messages, oldest first. Sending (owner's session only) goes through the line's provider and is stored as an outgoing message. At most 100 000 messages; the oldest go first. Text is at most 1600 runes, cleaned by `textcap`.

## Calls

`tel_calls` and `numbers-calls` exist so call events from a provider (or a later SIP endpoint) land in the same store: line, other number, direction, status, duration. No adapter produces call events yet, so the list is empty.

Logs carry account and line ids, counts and error codes only (SEC-3).
