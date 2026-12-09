# mailparse

The untrusted-content boundary for email (SEC-2): every message Popcan receives, from IMAP or from an inbound webhook, is parsed here and nowhere else.

- `Parse(raw)` reads an RFC 5322 message with `emersion/go-message`: Message-Id, In-Reply-To and References (angle-bracket ids, at most 30), From, Reply-To, To and Cc (at most 50 each, addresses lower-cased), the decoded Subject, Date, and a plain-text body: the first `text/plain` part, else the first `text/html` part turned into text by `HTMLText` (scripts, styles and the head dropped, block tags become line breaks). Attachments are counted, never stored. `Images` lists the remote images of the HTML part through `HTMLImages`: `http` and `https` URLs without credentials, at most 2048 bytes each, at most 20, duplicates and tracking pixels (width or height 0 or 1) skipped; nothing is fetched here. `Links` lists the anchors of the HTML part through `HTMLLinks`: the `href` (same URL rules as images) with the anchor text folded to one line of at most 200 bytes, at most 40, duplicates once; they feed sign-in link detection in `internal/msgscan` and are never fetched or opened here. `SniffImage` names the type of fetched bytes (PNG, JPEG, GIF or WebP) and returns empty for anything else. Unknown charsets and encodings are skipped instead of failing the message.
- Webhook formats, each returning a raw RFC 5322 message that then goes through `Parse`, so "Show original" works for every source:
  - `Raw`: the body is the message (a Cloudflare Email Worker or any MTA pipe POSTing `message.raw`).
  - `Mailgun`: a route that forwards to the URL; checks the signature (`HMAC-SHA256(signing key, timestamp + token)`, hex) and a timestamp within 15 minutes, then uses `body-mime` (routes to a URL ending in `mime`) or rebuilds a message from `from`, `To`, `subject`, `body-plain`, `body-html` and `message-headers`.
  - `SendGrid`: Inbound Parse with "POST the raw, full MIME message"; the `email` field.
  - `Postmark`: the inbound JSON; `RawEmail` when the server includes it, else a message rebuilt from `FromFull`, `To`, `Cc`, `Subject`, `TextBody`, `HtmlBody` and `Headers`.
  - `Mailjet`: the Parse API JSON; a message rebuilt from `From`, `Recipient`, `Subject`, `Text-part`, `Html-part` and `Headers`.
  - `Brevo`: the inbound JSON (`items`); one rebuilt message per item, at most 20 per request, items without a sender skipped.
- `Synthesize` builds that rebuilt message; every header value is folded to one line with control characters dropped, so a field cannot inject headers.

Limits: 8 MiB per message, 64 parts, 2 MiB read per part, 64 KiB runes of body text, 128 form fields of at most 256 KiB (the raw MIME field may be 8 MiB). All text passes through `textcap`. Errors: `ErrTooLarge`, `ErrMalformed`, `ErrSignature`; they carry no content (SEC-3). Nothing here panics on any input (fuzzed: `FuzzParse`, `FuzzHooks`).

Replay: a replayed Mailgun request inside the 15-minute window is accepted by this package; the mail service drops it because the Message-Id is already stored for that mailbox.
