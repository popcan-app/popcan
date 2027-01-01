# appmsg

Takes the messages of apps on the server at `popcan.internal:9002` and hands each to an `appposts.Taker` (DECISIONS 611). `New` begins to serve, `Take` gets the connections of the gate, `Close` ends them.

| Request         | Form    | Title, text        | Important                                                     |
| --------------- | ------- | ------------------ | ------------------------------------------------------------- |
| `POST /message` | Gotify  | `title`, `message` | `priority` 8 and up, a number or text                         |
| `POST /notify`  | Apprise | `title`, `body`    | `type` is `failure`, or `popcan://important` stands in `urls` |

- Both are taken as JSON and as `application/x-www-form-urlencoded`; slashes may be doubled. A link of Gotify, `extras."client::notification".click.url`, goes before those in the text.
- A token is never looked at. The socket says which app it is.
- Nothing is ever given back: every other path is 404, every other method 405, and the answer to a message is always `{"id":1}`.
- 200 means kept, or left out by a choice of the owner or a limit. Some apps switch a notification off for good after a few failures, so nothing else is told. 503 means that the store did not keep it. Too long is 413, another kind of body 415, no title and no text 400.

Limits: 64 KiB for a request, 30 seconds for it to come, 5 seconds for the store, since an app may wait no longer than 6. An app that hangs up after the whole request has sent it all the same.

`testdata/*.http` are requests of real apps, recorded at the versions their packs pin, with invented names. `posts.json` is what becomes of them (`-update`). Fuzzed: `FuzzRead`.
