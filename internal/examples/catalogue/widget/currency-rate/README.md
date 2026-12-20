# Exchange rate

A source with `every: "daily"` and `around: "16:30"` loads the reference rates once a day, a little after they are published. It returns only what the widget draws: the rates of the last days, oldest first. The render works out the change and picks an arrow.

- `meta.hosts` names the API's host; nothing else is reachable.
- Settings `from` and `to` choose the pair; a change of settings runs the source again at once.
