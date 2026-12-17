# apps

The Apps section's list (DECISIONS 159): every app of the phone as a workspace, with who uses it, what it waits for and what is new.

- **Overview** puts together what others own: works and their queue (`internal/work`), the owner on the main screen (`internal/slots` and the phone's task in front, looked up at most every 5 seconds and only while the owner is there), open requests and sign-ins, unread notifications, installs (`internal/appinstall`), updates (`internal/appupdates`) and the last use (`internal/apphistory`). `state` is the most urgent of them, in this order: `ask`, `you`, `agent`, `installing`, `next`, `off`, `ready`; every field behind it is in the row too.
- **Faces.** Names, versions, signers and the main colour of the icon are kept in `app_faces`, read again on package events, so the list is there while the phone sleeps and costs no call to it. At most 20 colours are worked out at a time. Apps without an icon to start them are left out, except those that are turned off.
- **Copies.** The phone lists the apps of its main user only. A copy in an Android profile is remembered when Popcan makes or uses one, and forgotten with the app or the profile. A copy made with other means is not known.
- **Who sees what.** What waits in Inbox and unread counts need `inbox.read`. The history of an app and its rules are the owner's session only (the rules can be read with `devices.read`).
- **Events.** `GET /api/v1/apps/events` sends `changed` and nothing else. While a panel listens, the list is compared with itself every 2 seconds, without the phone; time alone is not a change. At most 64 listeners, 15 minutes each.
- `Busy` and `Anyone` tell the installs who must not be disturbed.
