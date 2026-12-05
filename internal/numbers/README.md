# numbers

The Numbers section: provider accounts, their lines (phone numbers), SMS conversations, the call history, spending and what agents may do. Served under `/api/v1/numbers`; provider webhooks under `/api/v1/hooks/numbers/{hook}` (GET and POST).

## Services and lines

Connecting a provider (`zadarma`, `twilio`, `telnyx`, `vonage`, `plivo`; see `internal/telephony/*` for which credential is which) checks the credentials by listing the account's numbers, then keeps the secret in Stash through `secrets.Store` (read as "Numbers") and imports every number as a line (at most 200 lines in all). Vonage needs a second secret, the signature secret; both live in the same Stash entry (API secret, a newline, signature secret), so nothing secret is stored in the Numbers tables, and an update may change either part. "Refresh" re-checks the credentials, imports new numbers and refreshes the balance; a failure is recorded as `auth`, `connect`, `provider` or `secret`. At most 20 accounts. Disconnecting removes the account's lines, conversations and its Stash entry.

Lines can be renamed (a name is required), recoloured, turned off, and have SMS switched off; a turned-off line or one with SMS off takes no SMS and sends none. Changing a line is for the owner's session only.

Releasing a line (owner's session only, the request must carry the line's number as typed confirmation, compared after `telephony.Normalize`) gives the number back through the provider where the adapter is a `telephony.Releaser` (Twilio, Telnyx, Vonage, Plivo) and then deletes the line with its conversations and calls. When the provider refuses, the line stays. Where the provider has no release API (Zadarma) the number is only unlinked: the line goes and the number is remembered in `tel_unlinked`, so a refresh does not bring it back.

## Receiving SMS

- Webhooks: each account has its own hook URL with a 43-character random id. The adapter checks the provider's signature before anything is read (Zadarma HMAC-SHA1, Twilio HMAC-SHA1 over the public URL, Telnyx Ed25519 with a 5-minute window, Vonage HMAC-SHA256/512 over the parameters with a 5-minute window, Plivo V3 HMAC-SHA256 over the public URL and a nonce) and answers in the provider's format. Twilio and Plivo sign the URL they called, so Popcan rebuilds it from the `server.origin` setting (or the request's host); the overview returns `server.origin` as `hookOrigin` and the panel shows hook addresses on it. Answers: 401 bad signature, 404 unknown hook, 400 malformed, 413 over 256 KiB.
- Polling: providers that list received messages (Twilio) are polled every 2 minutes per SMS line, from a day before the last poll, so a server with no public URL still receives SMS.
- A message to a number that is not one of the account's enabled SMS lines is acknowledged and dropped. Messages from blocked numbers are dropped. Duplicates (same provider message id in a conversation; for Zadarma a hash of the signed payload) are stored once, so a hook and a poll of the same SMS, or a replayed hook, add nothing.
- Each inbound text gets `msgscan.Code` and `msgscan.Lure`; conversations carry "has a code" and "looks like phishing". Both are display hints only (SEC-9, SEC-12).
- Block likely spam (`numbers.blockSpam`, on by default): an inbound message flagged as a lure from a number the owner never wrote to and that is not in Contacts is stored with `blocked` set; it adds no unread count and no new-message signal. The owner still sees it in the conversation, marked.

## Conversations and contacts

A conversation is one line and one other number. Lists are newest first with keyset cursors; a conversation returns its latest 200 messages, oldest first. When the other number matches a phone of a contact (read-only lookup over the `contacts` table, at most 5000 contacts and 20 phones each, numbers compared after `telephony.Normalize`), conversations and calls carry the contact's name. At most 100 000 messages; the oldest go first. Text is at most 1600 runes, cleaned by `textcap`.

## Sending and what agents may do

The owner's session sends at once. API tokens (MCP clients, scripts, the built-in agent) follow the owner-only settings:

- `numbers.agentsReadSms`: `nothing` (every read of conversations is 403), `codes` (only conversations with a code are listed, without previews; a conversation returns only its messages with a code, with the text blanked and the code kept; any other conversation is 404) or `everything`. An unknown value reads nothing. The call list needs `everything`, and the overview leaves out blocked numbers below `everything`.
- `numbers.agentsSendSms`: `never` (403), `ask` (the message is kept in `tel_pending` and an Inbox approval is created; it is sent only when the owner allows it in the Inbox, checked again against the line and the spending limit at that moment; deny, expiry or a replayed resolution sends nothing), or `replies` (sent only into a conversation where the other side has written; anything else is 403). An unknown value refuses. A token's send never returns a conversation its read policy hides.
- `numbers.signupLine`: the line agents use when a site asks for a phone; the overview returns it only while the line exists.
- Marking read, deleting conversations, blocking, changing or releasing lines and drafting are for the owner's session only.
- At most 200 sends wait for approval; they expire after 24 hours.

## Spending

`Send` stores the price the provider returns with the message (micro-units and currency; Zadarma, Twilio when already priced, Telnyx, Vonage). The spending limit is `numbers.stopAtCents` (in cents of whatever currency a provider reports; reached when any one currency's recorded spend of messages sent this calendar month, UTC, reaches it) and `numbers.stopAtMessages` (count of messages sent this month); 0 is no limit. When reached, every send is refused (409) and the overview says `paused`. `numbers-usage` returns the recorded spend per currency and per line, the sent count, the limits, and each account's cached balance and the provider's own month spend (refreshed every 30 minutes and on "Refresh"; Zadarma, Twilio, Telnyx, Vonage and Plivo report a balance; Zadarma and Twilio a month spend).

## Calls

Call history is read-only. Accounts whose adapter is a `telephony.CallLister` (Twilio, Plivo, Zadarma) are listed every 10 minutes: the first time a week back, then from an hour before the last listing, at most 500 calls a run. Calls are filed under the line whose number they used, or under the account's only voice line when the number is not one of its lines; deduplicated by the provider's call id. Unknown statuses become `failed`, durations are capped at a day. Calls from blocked numbers are marked blocked. Placing, answering, recording and voicemail are not built.

## Drafting

`numbers-draft` (owner's session only) gives the latest 20 messages of a conversation, fenced and introduced as untrusted, to a `Drafter` (the built-in agent's model, when the agent is on and the owner allowed an external model) and returns its text cleaned and capped at 1600 runes. The draft is only shown in the composer; nothing is sent.

Logs carry account, line and approval ids, counts and error codes only (SEC-3).
