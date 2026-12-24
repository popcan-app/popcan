# Widget modules

A widget module is one folder, `widgets/<slug>/`, with `index.tsx` as its entry. Everything comes from `"popcan/widgets"`. skills_save, skills_test and skills_apply take it like a skill, with `index.tsx` in place of `index.ts`; its slug is the folder's name.

```
widgets/<slug>/
  index.tsx        meta, the database, sources, actions, pages and the widget as the default export
  pages/<name>.tsx optional pages, each exporting definePage, re-exported from index.tsx
  test.ts          tests: testWidget measures the widget in every frame, testPage draws a page
  fixture.json     optional data to draw it with: what its sources answer, settings, rows
```

Three kinds of code live in one file:

- **render** (`defineWidget`, `definePage`): pure. It reads its settings, the clock, the weather, the module's database (`useRows`, `useRow`) and what sources kept (`useSource`). It never fetches, writes or reaches the phone, and opening a widget never runs anything on the server.
- **source** (`source({ every }, load)`): runs on the server's schedule as a run, may `fetch` hosts in `meta.hosts`, and returns at most 256 KiB, which the render reads with `useSource(src)` as `{ data, updatedAt, stale, error }`.
- **action** (`action({ mutates }, run)`): runs when the owner taps a button, a row, a check block or a capture, as the caller `widget` or `page`, with what the tap gives as input. `mutates: true` lets it write the database.

Kept values: `const [open, setOpen] = useState("open", false)` keeps a small value on the server for this widget, or for a page and its params, on every screen. The setter does nothing by itself; what it answers is a tap: `action={setOpen(!open)}`, `action={setOpen.toggle()}`, `action={setCups.step(1, { min: 0, max: 8 })}`. The tap runs no function: the server changes the value and draws again.

- A value is true or false, a number, or up to 64 letters, digits, dots, dashes and underscores (an id, never free text); the initial value gives its type. At most 16 keys.
- One tap changes one key. `step` and `toggle` count from the value on the server, so quick taps all count; `set` writes the value that was drawn, so it does not add up: never count with it. A step is at least 0.000001.
- Call `useState` at the top of render, outside conditions. A key a drawing leaves out is forgotten, and so is a value whose type a new version changed.
- Render every value a tap can set, and an unknown word like the initial one: after a new version a kept word may no longer be among your choices. When a render fails with kept values and works with the initial ones, all kept values of that widget, or of the page with its params, are forgotten. Test the values with `testWidget(widget, { state: { tab: "week" } })`.
- Sources and actions do not see these values. What they need, lists and texts go to the database through an action.
- Buttons, rows and scroll items of a widget and buttons of a page take such taps; a button with fields does not.

Links: `openPage(name, params)` makes the link `open:page:<slug>/<name>?k=v` to a page of the module. A page declares its params (`params: { mode: ["document", "qr"] }` or `"text"`); a link with another key or value is refused. A tap that needs words, a choice or a picture opens a page; a plain tap runs an action.

Before you write a module, find one close to it: examples_search with a few words, then examples_get. Copy its files into `widgets/<slug>/` and change them. For a new widget or page, propose two or three variants with variants_propose and let the owner pick one.
