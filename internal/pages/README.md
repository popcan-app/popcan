# pages

The Pages section of the panel (DECISIONS 154). Pages are drawn and stored by `internal/views`; this package shows them, runs their buttons and hands picked rows to a chat.

- `List` and `Get` read what is stored and tell `views` that the page is looked at (`SeenPage`). They never call the runner.
- `Press` runs the function behind a button the way `widgets.Tap` does (DECISIONS 141). The request names a tap and nothing else: the function, its fixed parameters and its fields come from the stored page. The function runs as caller `page`, never as the owner, and one that pays first asks through `Payments`.
- Picked rows are keys. The server reads each again (`views.Picked` for a table, the stored cards for a grid), refuses the press when one is gone, and gives the function the keys as `ids`.
- `page_taps` (migration 00297) holds the key of every press and question for a week, 5000 at most. The same key with the same content answers as before and does nothing; with other content it is refused. `Recover` settles what a restart cut off and starts nothing again.
- `Ask` opens a new chat of the owner with the owner's words and the picked rows, read again here, as JSON in `<page-rows>` with a line saying that they are data. Values of the Stash are masked before long texts are cut.
- HTTP: `pages-list` and `pages-get` (`data.read`), `pages-tap` and `pages-ask` (the owner's session only). None is on the lists of lite tokens or client chats.
