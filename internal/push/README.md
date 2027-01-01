# push

Sends what the Inbox marks to the owner's browsers while the panel is closed, over Web Push (RFC 8030, 8188, 8291, 8292). `Register` serves `/api/v1/push`; the service worker is `web/src/push/worker.ts`.

- **What is sent.** `internal/inbox` puts a `PushKind` on an item: requests always, app notifications with `notify.apps` at `push`, failures and news of servers with `notify.failed` at `push`, calls of apps unless `notify.apps` is `off`. `internal/calls` says when a call rings and when that ends (`Ring`, `RingOver`).
- **One worker** (`Run`, `Pass`) compares `push_notes`, one row for each matter and device, with the Inbox. It wakes on every change of the Inbox and looks every 15 seconds while something is out, so it does not matter where or by whom a matter was settled.
- **Settled elsewhere.** What was not sent yet is dropped. What was sent is replaced, under the same tag and topic, by a notice without a sound that says nothing is left to do. It is not closed: a browser takes the right to push from a site whose push shows nothing. The browser that settled the matter is not told: an open panel asks what became of the notices on its screen whenever the counts of the Inbox change, and closes the settled ones.
- **Times.** Ten seconds pass before anything but a call is sent, so an answer in the open panel is in time. A notice lives until its request runs out, at most a day; one of a call a minute. A busy service (429, 5xx, no answer) is asked at most 8 times with growing pauses, or when it says so, never more than an hour later.
- **An app on the server** gets one notice in ten minutes for the messages of its day, with its picture, and the next says how many came. A mail with a code or a link and an important message do not wait. No notice has the words of a mail with a code or a link, `words` or not.
- **Each device is sent to by itself**, its ringing calls first, so a push service that does not answer holds up no other device. A try is counted before it is made: what ends meanwhile is followed by its end.
- **Limits.** 20 devices, 60 notices in an hour to each beside questions and calls, titles of 120 and texts of 400 characters, padded to a multiple of 512 bytes, so their length says little.
- **The locked screen** shows that something came and from which app, never a code, a message or a title (`brief`), until the owner turns `words` on for that device.
- **The key** is made on the first call of `push-key` and lies in Stash as a private secret. When it is gone or no longer fits, every device ends, since its push service knows no other key.
- **Devices** belong to a sign-in of the owner. Signing out or ending that sign-in ends the device, also when that happened while Popcan was off; one that runs out does not. `push-device-renew` keeps a device under a new sign-in or a new address and never brings back one that was ended. A restore on the same server brings back no device that was removed since and keeps the present choice about words (`internal/backup`). A push service that answers 404 or 410 ends its device.

## Untrusted

The address and the keys of a subscription come from a browser. `parse` takes `https` on port 443 at a name, without a user, 1024 characters at most, a point on P-256 and a secret of 16 bytes (`FuzzParse`). `NewClient` reaches the internet alone (`dialguard.Public`), follows no redirect, uses no proxy, waits 10 seconds and reads no body.

## Another sender

A browser holds one subscription for each registration of a service worker, with one key. The panel registers the worker under `/push/` and no page lies there, so a second sender can register the same file under a scope of its own.

Tests use `pushtest`, a push service that checks the signature and decrypts each notice with code of its own.
