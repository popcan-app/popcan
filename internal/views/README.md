# views

Keeps what skills draw from their databases (DECISIONS 149): the widgets of `widgets.tsx` and `widgets/*.tsx` and the Wallet items of `wallet.ts`. Pages, cards and the API read the stored result; nothing that opens a page ever wakes the script engine.

- `Touch(slug)`, `TouchAll` and `DataChanged` only mark a skill. `Run` draws the marked ones once their writes have paused for 300 ms, and at the latest after 3 s. `Flush` does it at once and answers whether the engine was gone; a skill it could not draw stays marked and is tried again after 30 s.
- A skill is drawn only while it is active and the owner has approved the view. Before drawing, the migrations of `defineDatabase` run. A view whose data version (`agentdata.Versions` of every database it reads) and code version are the stored ones is not drawn again, and neither is one that failed on the same two, except for a time limit.
- The answer of the runner is untrusted (`FuzzDecode`). A widget goes through `widgets.Publish`, a Wallet item through `wallet.Publish`: the same checks as `widget_define` and `wallet.upsert`. All sizes or items are stored, or none.
- When a view fails, what was drawn before stays and `rendered_views.error` holds the reason, with values of the Stash masked and at most 400 characters. A view that is gone from the code takes its widget or its items with it.
- `table.go` is the query descriptor of a big table: table, columns, order, search, filter, a fixed `where` and one child table. Every name is checked against the schema of the database when the view is drawn. `Page` answers a page of it (at most 200 rows) with `sqlview.Page`; a table of another skill is checked against `db:read:<skill>` again on every page.
- HTTP: `views-list` (`skills.read`), the state of every view; `views-table` (`data.read`), a page of a table. Neither is on the lists of lite tokens or client chats.
