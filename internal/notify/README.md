# notify

Routes what the owner hears about by the `notify.*` settings. The Inbox is the only channel today; push channels are not built, so `push` behaves like `inbox`.

- `AppNotifications` answers whether device app notifications go to the Inbox (`notify.apps` is not `off`).
- `Failed` posts a failed task or backup at once, or, when `notify.failed` is `digest`, keeps it for the daily digest. At most 100 failures are kept; the rest are only counted.
- `Tick` posts the digest once a day from 09:00 in the server's time zone, when something is waiting.
- Failure titles are written by Popcan (task names are the owner's own), never device or model content.
