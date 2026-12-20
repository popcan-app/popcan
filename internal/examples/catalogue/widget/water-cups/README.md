# Glasses of water

A tap on the button runs `drink`, an action with `mutates: true`: the only place that writes. The render reads the count with `useRow` and draws it as a ring towards `config.goal`, which the owner may change in the widget's settings.

- `dependsOn: { clock: "15m" }` gives the render the server's time, so the count starts again at midnight without a write.
- The action takes no input, so a plain button is enough; a tap that needs words or a choice opens a page instead.
