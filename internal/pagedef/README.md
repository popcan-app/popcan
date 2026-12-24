# pagedef

The form of a page that a skill draws (DECISIONS 154): a tree of `text`, `heading`, `table`, `grid`, `widget`, `tabs`, `image`, `button`, `ask` and `capture`. It is data. There is no block for HTML, styles, scripts or an address that loads by itself, and unknown members are refused.

- `Decode(raw, slug)` checks what the runner sent and returns the page with the queries of its tables by block id; the caller checks those against the schema. A button runs only a function of the same skill. `from` of a button or question names a table or grid of the page with `select`. Pictures are `asset:` references.
- `Parse(stored)` reads a kept page. `Show(maker, look)` is the page for the panel: pictures as paths, widgets drawn, and an id for everything that can be pressed, with the list of those taps.
- A tap's id follows from what it does and says, the page's title and what stands above it, also for buttons in a grid or a widget, and with `from` from the query of the table. So a press of a button that changed or moved under another heading is told apart from one that is still the same.
- A page with a typed field is refused when the words around it ask for a secret (`secret.go`): everything before and after it, in widgets, captions and the description, but not other tabs or the items of a grid, which are data.
- Widgets on a page have no `check`, `counter`, `choice`, `prompt` or `reveal`: their values are kept for a card of the home page. A page has buttons with `fields` instead.
- `capture` asks the owner for a picture: `mode` `document`, `qr` or `photo`, `action` a function of the same skill, an optional `label`, at most one per page (tabs included). `Show` gives it a tap with `Capture` set; its id includes the mode, so a capture never shares an id with a button of the same words. `internal/pages` does the rest.
- A widget on a page may link to pages of its own skill only (`open:page:<slug>/…`); whether the page is declared is checked when the page is stored (`views`).
- A button without fields, params and rows may change a kept value (`state:`, DECISIONS 234) that the page's render names in `state`. `Page.States` holds those; they are kept beside the page and never in it. The id of such a tap leaves out the words around it.
- Caps: 200 blocks, one level of tabs with 12 of them, 12 tables, 40 widgets, 200 cards in a grid, 60000 characters, 256 KiB stored, 50 picked rows.

`FuzzDecode` is its fuzz target.
