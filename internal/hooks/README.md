# hooks

What a task can wait for: a notification, a mail, an SMS, a call that was written down, an update of an app, or a new file on the phone.

- `Filter` says which events count. It has to be narrow: an app for notifications and updates, a sender or words for mail, SMS and calls. `Valid` answers its one stored form, `Text` says it in plain words for an approval. A notification of an app's copy is of `com.example.shop@10`: a filter for the main app does not match it, and one for the copy matches nothing else (DECISIONS 331).
- A filter for files needs an app, a type (`application/pdf`, `image/*`), words of the name, or the kind `print` or `download`; `saved` alone is too wide. The path in the event is not cleaned of codes: a changed one would name no file.
- `Event` is what the function or the agent gets. `Clean` caps it and takes one-time codes and the secret parts of links out; who wants a code asks for it with `codes.wait`.
- `Need` is the right to read the content of each kind.
- `Hub` keeps what arrived in the last ten minutes in memory, for runs that wait in `hooks.waitMail` and the like.

The package knows no database and no device. `internal/tasks` keeps the events of each hook, `internal/app` feeds both.

A word of a filter never matches the notes `Clean` leaves (`<code 6>` and the like): the sender did not write them.
