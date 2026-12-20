# Shopping list

The check block keeps what the owner ticks and, with `action={useAction(tick)}`, runs `tick` with `{ id, done }` for each tap. Adding an item needs words, so the widget's button opens a page whose button takes a field.

- `useAction(fn)` turns an exported action into the reference a block takes.
- A page of the module is exported with `definePage`; `openPage("add")` links to it.
