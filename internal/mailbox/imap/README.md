# mailbox/imap

`mailbox.Fetcher` and `mailbox.Lister` over IMAP with `emersion/go-imap/v2` (MIT). One connection per `Fetch`: dial (implicit TLS, STARTTLS or plain), LOGIN, SELECT the folder read-only, `UID SEARCH UID n:*`, `FETCH RFC822.SIZE FLAGS INTERNALDATE`, then `BODY.PEEK[]` for messages up to 8 MiB, LOGOUT.

Configuration: `Options.TLSConfig` (tests pin a CA; default verifies the host name with TLS 1.2+) and `Options.Timeout` (dial and per-step; the whole fetch is bounded by four timeouts or the context deadline, whichever is first). The context closes the connection when it is canceled.

`Folders` runs `LIST "" *` (with `RETURN (SPECIAL-USE)` when the server supports it), skips `\Noselect` and non-existent folders and names that are not printable, and maps special-use attributes (or the usual names when there are none) to roles.

Quirks: a failed LOGIN is always `ErrAuth`, whatever the server said. Messages over 8 MiB are skipped and never retried. Tests run the contract suite against go-imap's in-memory server.
