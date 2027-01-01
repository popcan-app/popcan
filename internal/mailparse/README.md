# mailparse

The untrusted-content boundary for email (SEC-2): every message Popcan receives is parsed here and nowhere else.

- `Parse(raw)` reads an RFC 5322 message with `emersion/go-message`: Message-Id, In-Reply-To and References (angle-bracket ids, at most 30), From, Reply-To, To and Cc (at most 50 each, addresses lower-cased), the decoded Subject, Date, and a plain-text body: the first `text/plain` part, else the first `text/html` part turned into text by `HTMLText` (scripts, styles and the head dropped, block tags become line breaks). Attachments are counted, never stored. `Links` lists the anchors of the HTML part through `HTMLLinks`: the `href` (`http` and `https` without credentials, at most 2048 bytes) with the anchor text folded to one line of at most 200 bytes, at most 40, duplicates once; they feed sign-in link detection in `internal/msgscan` and are never fetched or opened here. Unknown charsets and encodings are skipped instead of failing the message.
- `ParseShown(raw)` is the same with the text of the HTML part first, for apps whose plain part is a poor copy of it, full of marks and addresses of pictures (`internal/appmail`).

Limits: 8 MiB per message, 64 parts, 2 MiB read per part, 64 KiB runes of body text. All text passes through `textcap`. Errors: `ErrTooLarge`, `ErrMalformed`; they carry no content (SEC-3). Nothing here panics on any input (fuzzed: `FuzzParse`).
