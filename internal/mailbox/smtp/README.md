# mailbox/smtp

`mailbox.Sender` over SMTP submission with `emersion/go-smtp` and `go-sasl` (MIT). Dials with implicit TLS (port 465), STARTTLS (587) or plain (a local bridge), says EHLO, authenticates with PLAIN when a username is set, then MAIL, RCPT for each recipient (at most 50) and DATA. Bare line feeds in the message become CRLF.

Addresses are checked before anything is sent: one `@`, at most 320 bytes, no CR, LF, angle brackets, spaces or NUL, so an address cannot smuggle a command. Reply codes 530, 534 and 535 map to `ErrAuth`, any other refusal to `ErrRejected`, transport failures to `ErrConnect`, or to `ErrUnsure` once the whole message was handed over and no reply came; no server text is kept.

Configuration: `Options.TLSConfig`, `Options.Timeout` (as in `imap`) and `Options.HelloName` (default `localhost`).
