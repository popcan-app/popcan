# Split the bill

Every tap changes one value the server keeps for this widget; no function runs, the widget is only drawn again.

- `setBill.step(5, { max: 9999 })` counts from the value on the server, so quick taps all count, and stops at the limit.
- `setTip(nextTip)` sets the next choice, which the render works out; `setWhole.toggle()` turns a flag over.
- All `useState` calls stand at the top of the render: a key a drawing leaves out is forgotten.
- Use a database and an action instead when the value is a list, a text, or something a source or another page needs.
