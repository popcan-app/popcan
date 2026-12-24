# House style

Every module and example is written the same way, so that an agent reads any of them at once.

- One default export: the widget made with `defineWidget`. Everything else is a named export: `meta`, `db`, each source, each action, each page.
- `meta` first, then the database, then sources, then actions, then pages, then the widget. Helpers that are not exported sit just above what uses them.
- English identifiers and words. Short, plain names: `forecast`, `save`, `scan`, not `fetchForecastDataSource`.
- Almost no comments. A name or a small helper says what the code does; a comment is only for what no name can say.
- A source returns only what the render draws, already shaped; the render formats it.
- Words on a widget are short: a label of one or two words, a number in `big`. testWidget fails on words that do not fit in any frame.
- Every module has `test.ts` with at least `test("fits", () => testWidget(widget, fixture))`, and a test per page with testPage.
- Data for tests and variants lives in `fixture.json`: `{ "config": {}, "sources": { "<source>": { "data": ... } }, "state": { "<key>": ... }, "sql": ["insert ..."], "clock": {...} }`.
- Pictures are part of the card: a figure, a scene, an icon or a drawing from the face, never a small loose icon. One palette, no raw colours.
