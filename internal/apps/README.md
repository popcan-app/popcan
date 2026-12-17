# apps

The Apps section's list (DECISIONS 159): every app of the phone as a workspace, with who uses it, what it waits for and what is new.

- **Overview** puts together what others own: works and their queue (`internal/work`), the owner on the main screen (`internal/slots` and the phone's task in front, looked up at most every 5 seconds and only while the owner is there), open requests and sign-ins, unread notifications, installs (`internal/appinstall`), updates (`internal/appupdates`) and the last use (`internal/apphistory`). `state` is the most urgent of them, in this order: `ask`, `you`, `agent`, `installing`, `next`, `off`, `ready`; every field behind it is in the row too.
- **Faces.** Names, versions, signers and the main colour of the icon are kept in `app_faces`, read again on package events, so the list is there while the phone sleeps and costs no call to it. At most 300 colours are worked out at a time. A phone that does not answer is asked again after 30 seconds at the earliest. Apps without an icon to start them are left out, except those that are turned off.
- **Copies.** The phone lists the apps of its main user only. A copy in an Android profile is remembered when Popcan makes one or an agent really got into one, and forgotten with the app or the profile. A copy made with other means is not known.
- **Who sees what.** What waits in Inbox and unread counts need `inbox.read`. The history of an app and its rules are the owner's session only (the rules can be read with `devices.read`).
- **Work that did nothing yet.** `Begun` names the skill, task and starter of a run from its start, since it holds its apps, or waits for them, before its first call.
- **Updates.** `GET /api/v1/apps/updates/list` joins what the sources have with the jobs under way and the last failure of the same version. `files` are the apps whose version came from a file and that no source has a newer one for: the owner brings their updates.
- **Events.** `GET /api/v1/apps/events` sends `changed` and nothing else. While a panel listens, the list is compared with itself every 2 seconds, without the phone; time alone is not a change. At most 64 listeners, 15 minutes each.
- **Asks.** Requests name their app when a skill run, or an agent that works in an app, makes them. An approval inside a chat is shown at the app that chat acted in last.
- `Busy` and `Anyone` tell the installs who must not be disturbed. While the owner is there and the phone does not say in which app, every app counts as theirs.
