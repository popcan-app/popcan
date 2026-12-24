# Split the bill

Every tap changes one value the server keeps for this widget; no function runs, the widget is only drawn again.

- `setBill.step(5, { max: 9999 })` counts from the value on the server, so quick taps all count, and stops at the limit.
- `setPeople.step(1, { max: 8 })` and `setPeople.step(-1, { min: 1 })` count people the same way, up and down.
- `setTip(nextTip)` sets the choice that was drawn, so it does not add up: two quick taps on the same drawing move it once. Fine for a few choices, wrong for a count. `setWhole.toggle()` turns a flag over.
- All `useState` calls stand at the top of the render: a key a drawing leaves out is forgotten.
- Use a database and an action instead when the value is a list, a text, or something a source or another page needs.
