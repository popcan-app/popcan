# Pages

```tsx
export const scan = definePage({
  name: "scan",
  title: "Scan",
  params: { mode: ["document", "qr"] },
  render({ params }) {
    return (
      <>
        <Heading>Scan</Heading>
        <Capture mode={params.mode ?? "document"} onResult={save} />
      </>
    )
  },
})
```

- A page opens at `/pages/<slug>/<name>` in the panel, from a widget by `openPage(name, params)`, and is drawn on the server like a widget: pure, from the database.
- `params` lists the values each key takes, or `"text"`. Values are at most 64 characters of letters, digits, `.`, `_` and `-`; at most 8 keys.
- Blocks: `Heading`, `Text`, `Table` (a table of the database the server pages, searches and filters with `where`), `Grid` and `Item`, `Tabs` and `Tab`, `Stats` and `Stat`, `Chart`, `Image`, `Blocks`, and one `Capture` per page.
- `Capture` takes a picture (`document`, `qr` or `photo`); the server keeps it, reads a code on it and runs the action `onResult` with `{ asset, code? }`.
- `useState(key, initial)` keeps a value for the page and its params, for tabs, filters and counts: `<Button label="Week" action={setRange("week")} />` draws the page again with it. A set of params nobody opens for a week goes with its values.
- A page may live in `pages/<name>.tsx`; re-export it from `index.tsx`.
