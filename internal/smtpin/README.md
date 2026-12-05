# smtpin

The built-in SMTP receiver for Mail aliases. It accepts mail only for addresses its `Sink` accepts (alias domains), never relays, and hands each message as raw bytes to `Sink.Deliver`, which parses it in `internal/mailparse`. Everything a peer sends is untrusted (SEC-2).

- `Listen(addr)` starts, moves or (with "") stops the listener; the address comes from the `mail.smtpListen` setting, so it can change at run time. `Close` is `Listen("")`.
- Limits: messages up to 8 MiB (`MaxBytes`), 20 recipients per message, 32 connections at once (a connection past that gets `421 Too many connections` and is closed at once), 30 `MAIL FROM` per peer per minute (an IPv4 address or an IPv6 /64), 600 `MAIL FROM` per minute from all peers together (`GlobalPerMinute`); the peer table holds at most 4096 peers per minute and is never reset early, so a new peer is refused with `421` while it is full, one minute of idle time per command. No AUTH, no TLS: put a reverse proxy or the relay in front when the port is public.
- `CleanAddress` lowercases and checks an envelope address (one `@`, printable ASCII, no SMTP specials, at most 254 bytes); a bad address gets `553`.
- Replies: `550` for a recipient the sink refuses, `552` for a message over the cap, `554` when the sink returns `ErrRejected` (a permanent refusal) or there is no recipient, `451` for any other sink error so the sender retries, `421` when a peer is over its rate.
- A panic in the sink is recovered and answered with `554`; logs carry recipient counts and sizes only, never addresses or content.
