# desk

The store of what apps on the server write. `Desk` is the `Taker`, the `Ways` and the `Service` of `internal/appposts`, over `app_posts` and its tables (`internal/store/queries/app_posts.sql`), and it writes the rows of the Inbox in the same transaction. `New` takes all it needs in `Options`; `internal/app/appposts.go` gives it. It is a package of its own so that the apps can use the contract without the Inbox.

- **Whose a mail is** (`desk.go`). `owner@popcan.internal` is the owner. Then counts what the owner said of an address in this app, then what Popcan made for a person, their login in the app, their address in Popcan and the owner's login. Exactly one person has to fit, and has to have the app. A login that turned out to be taken by somebody else does not count. Everything else is a mail to a stranger.
- **Words** (`words.go`). Every link in the text is cut down to its host, and the code is taken out of title and text; both stand in fields of their own. The button gets a link of the app itself, one that signs in, confirms or resets before others, and a foreign one only if it looks like such a link. Own means the same scheme, host and port.
- **Limits** (`desk.go`). 60 posts an hour and 500 a day for each app, 20 mails a day with a code or a link beside them, 5 important ones a day. What is over that is a number in `app_post_counts`. The same words within ten minutes of one day raise `times`. They are compared by a keyed hash whose key lives as long as the process, since a plain one would give a short code away.
- **Numbers** count what the owner may hear of. Messages for others alone are in none.
- **Ways** (`ways.go`). `Prove` waits a minute for a post of its kind and keeps it out of the Inbox. Any post makes its way `working`.
- **Answers** (`service.go`). Every answer to the owner goes through `owners`, which hides what is not theirs; only `Show` does not, and it writes down when. Answers to a person ask each time whether they still have the app.
- **Tidying** (`Run`, `Tidy`): 90 days, 7 for mail to strangers, 500 for each person and app.
