# msgscan

Pure scanners over the text of an SMS or an email body, used to decorate messages in Mail and Numbers.

- `Code(text)` returns a one-time code: 4 to 8 digits, optionally in two or three groups split by one space or dash (`482 113`, `551-090`), only when the text also names a code (`code`, `OTP`, `PIN`, `verification`, `код`, …). Amounts (`€9.99`), times (`16:00`), years (`2026`), runs of more than 8 digits (phone and order numbers) and digits glued to letters are skipped. Grouping is normalized to single spaces. Empty when nothing matches.
- `Lure(text)` is true when the text carries a link and an urgency or prize phrase (`locked`, `verify your`, `you won`, …). It is a display hint ("looks like phishing"), never a security decision (SEC-9, SEC-12).

Guarantees: only the first 8 KiB are scanned; linear time, no regular expressions; never panics on any input (fuzzed).
