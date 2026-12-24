# mailbox

The contract between the mail service and the protocols that reach a mail provider: `Fetcher` pulls new messages from a folder, `Lister` lists the folders, `Watcher` waits for changes in one folder, `Sender` submits one message. Implementations: `imap` (Fetcher, Lister, Watcher) and `smtp` (Sender). The conformance suite is `mailboxtest`.

## What an implementation must do

`Fetch(ctx, srv, folder, cur, limit)`:

- returns messages with a UID above `cur.LastUID`, oldest first, at most `limit` of them, and the cursor to pass next time; the cursor's `LastUID` never goes down while `UIDValidity` stays the same;
- on the first call (`cur` zero) or when the folder's UIDVALIDITY changed, returns only the newest `limit` messages and a cursor at the newest UID, so a large old mailbox is not downloaded;
- never marks a message as read on the server (`BODY.PEEK`);
- skips messages larger than 8 MiB (the cursor still moves past them);
- maps a rejected sign-in to `ErrAuth`, a dial or TLS failure to `ErrConnect` (a sender answers `ErrUnsure`, an `ErrConnect` too, when the connection broke after the whole message was handed over), a folder the server does not have or does not open to `ErrNoFolder`, anything else from the server to `ErrProtocol`; errors carry no server text (SEC-3, MOD-6);
- honours the context's deadline and cancellation.

`Folders(ctx, srv)` returns the selectable folders with their special-use role (`inbox`, `sent`, `archive` for Archive and All Mail, `trash`, `junk`, `drafts`, or none), at most `MaxFolders` (500), the inbox first and then by name; errors as for `Fetch`.

`Watch(ctx, srv, folder, changed)` keeps a connection open on the folder (IMAP IDLE) and calls `changed` when the server reports new or removed mail; it returns the context's error when the context ends, or an error as for `Fetch` when the connection fails, and the caller decides when to watch again.

`Send(ctx, srv, from, to, raw)` submits `raw` as is (the caller builds the message), authenticating with PLAIN when `srv.Username` is set. A rejected sign-in is `ErrAuth`, a refused sender, recipient or message `ErrRejected`.

`Server.Security` is `tls` (implicit TLS), `starttls` or `none`. `none` is meant for a bridge on the same host (DavMail, Proton Bridge); the panel warns about it.

Run the suite from an implementation's tests with `mailboxtest.RunFetcher(t, factory)` or `mailboxtest.RunSender(t, factory)`.
