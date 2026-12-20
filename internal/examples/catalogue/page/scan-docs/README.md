# Scanned documents

The widget has no form of its own: a tap that needs a camera opens a page with `openPage("scan", { mode })`, which becomes the link `open:page:<module>/scan?mode=document`. The page declares the params it takes, so no other value opens it.

- `<Capture>` takes a picture in the panel; the server keeps it as an asset, reads a code on it and runs `save` with `{ asset, code? }`.
- `save` is an action with `mutates: true`, the only part that writes the database.
- The widget only reads the count with `useRows`; the page lists the documents with a `Table` the server pages and searches.
