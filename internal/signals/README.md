# signals

One-time codes and sign-in links routed to the work (`internal/work`) that waits for them. Mail (`mail.OnNew`), SMS (`numbers.OnNew`), device notifications (the bridge) and calls a work waits for feed `FromMail`, `FromSMS`, `FromNotification` and `FromCall`; agents read them through `codes_wait` and `codes_list` (`internal/toolbox`) and skills through the `codes` module.

## What becomes a signal

- A message with a code (`msgscan.Code`, digits or a 6–8 character code of capitals and digits) is a signal of kind `otp`; one without a code but with a sign-in link scoring at least 0.6 (`msgscan.BestLink`: confirm, magic sign-in, reset; unsubscribe, privacy and image links never qualify) is a signal of kind `link`. Anything else is not stored.
- A message that looks like phishing (`msgscan.Lure`) keeps its code and its link and says `lure: true`: a warning for whoever claims it, since ordinary confirmation mail looks the same. A sign-in is never filled in with such a code by itself.
- Stored in the `signals` table, once per source message (`channel` + message id, or notification key and a hash of its text). Kept 24 hours, at most 5000 (when full, those older than 10 minutes are pruned first and new ones are dropped while it stays full). Agents and scripts see a signal only for 10 minutes (`Visible`), with `expiresIn`.
- The excerpt is the subject and text folded to one line of at most 160 characters with the code replaced by `<code N>` and every link by its site. It is untrusted text (SEC-2).

## Routing

1. **Exact.** A signal sent to a server-level key a work holds goes to that work: `line:<number>` or `line:<line id>` for SMS, `alias:<address>` and then `account:<mailbox id>` for mail. Two works cannot hold one key, so this is unambiguous.
2. **Scoring** among candidates: live works that told their access by calling `Wait`, `List` or `Expect`, and only those the owner's settings already let read that channel (mail: the mailbox is in the caller's list; SMS: allowed; notifications: the caller may read notifications or its work leases that app on the phone). Scoring never widens access (SEC-12).

| Feature                                                                                                                                                                                                                                                 | Weight |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------ |
| The message came to an address `mail_address` made for this work (`Given`)                                                                                                                                                                              | 0.9    |
| A notification from an app the work leases on the phone                                                                                                                                                                                                 | 0.5    |
| The sender's domain or the link's host shares a site (last two labels) with a host in the work's flows                                                                                                                                                  | 0.4    |
| The recipient (line number or mail address) is a phone number or address the work typed on a device (`Typed`)                                                                                                                                           | 0.4    |
| The work waits for it (`Wait` or `Expect` matching kind, channel, app and sender, from 3 minutes before until the wait ends)                                                                                                                            | 0.3    |
| It arrived within 3 minutes after the work's `POST` to an `/otp`, `/verify`, `/2fa`, `/login`, `/signin` or `/auth` path, or after it typed an address; a mail that names recipients counts only when it came to an address the work typed or was given | 0.2    |

The sum is capped at 1 and rounded to two decimals. A mail that came to another address than the one the work typed within the last 3 minutes does not count for the site of its sender. When Popcan fills in a saved login whose user name is no address, the login's own address counts as typed. The best candidate gets the signal when it scores at least 0.4 and no other candidate has the same score; a tie goes to nobody, and below 0.4 the signal stays only in the owner's Inbox and code lists. A signal routed to nobody is routed again whenever a work waits or lists, with what works hold and wait for then; one already routed stays with its work.

A code from a phone call (`FromCall`, channel `call`) skips both steps: it goes to the live work that opened the wait, or nowhere. Its sender and excerpt never hold the number, which may be the code.

## Codes from before

A signal is for a work only when it came after the work last typed the address or number it was sent to, else after that
address was made for the work, else after the work began (`candidate.since`). This holds for routing, claiming and listing,
also for the holder of a key. What a chat typed counts for its later works, so a code that came between two of them is
found. The message that started a work and a call it waits for are never too old. A mail counts from the time
the owner's mail server took it (`Mail.Received`) plus 2 minutes when Popcan sees it later than that, however long ago that
was; what the sender wrote as its date then counts for nothing. Without that time its own date plus 2 minutes counts, at
most 5 minutes back, and only when the date is less than 29 minutes old: further off, the sender's clock or time zone is
wrong.

## Claims

- `Wait(work, access, query, timeout)` returns the newest visible signal routed to that work, matching the query and allowed by the caller's access, and marks it claimed by the work in the same statement (`consumed_by` set only when empty). A signal is claimed once: its value reaches one work and never another. It waits up to `timeout` (at most 3 minutes), woken by every new signal; `ErrTimeout` when nothing came.
- `CallStopped(work, tell)` says that the owner stopped the wait for a phone call: waits of the work for the channel `call` answer `ErrStopped` at once until `CallAwaited`, and with `tell` so does one wait for a code of any channel, the one under way or the next. A code that came before is still handed out first. Waits for a link or another channel go on.
- A signal of an SMS or a call goes when that message or call is deleted (`SignalsForget`).
- While a wait accepts mail and the caller may read mail, `Options.Poll` is called with the caller's mailboxes at once and every 10 seconds until the wait ends (the server syncs those IMAP mailboxes; SMS needs no poll).
- `List(work, access)` shows the visible signals routed to the work, newest first, at most 50, with their match (`work`, `score`, `why`). Only a claimed signal carries the code; others show `codeLength`. A link is always given as its site and kind, never as an address, claimed or not. With a score from 0.4 to 0.7 the work learns that something came, not the value, until it asks for it with `Wait`.
- Links are never opened or fetched here. `Link(work, access, id)` gives the claimed link to `internal/linkopen` alone, `OpenLink` uses it up in one statement, and `Visits` and `Given` note the sites and the addresses a work used, each with its time, so that only those known before a message count for its link. A claim belongs to the work and, in a chat, to the later works of that chat. What works visited is kept in memory: after a restart the links they wait for ask the owner or stay closed.
- A caller with no access at all gets `ErrDenied`; a malformed query or work id `ErrInvalid`.

Trace records (`Options.Record`, kind `signal`) say when a signal is routed (`matched`, with the score, the reasons and `<code N>`, never the code) and when it is claimed. Logs carry signal ids, the channel and whether it was routed (SEC-3). `Sweep` prunes old signals and forgets ended works.

## A work that a message started

`Started` notes the message whose hook started a work (DECISIONS 151). A code in that message scores 0.8 for it, enough to win over another work that waits for something like it, and an exact key still wins over both.
