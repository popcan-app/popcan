# Weather now

A source fetches the forecast from Open-Meteo every 30 minutes; the render only reads what it kept with `useSource`. Before the first load it shows a placeholder, and after a failed load it keeps the last data and says it is old.

- `meta.hosts` names the one host the source may reach; the owner approves it.
- `retry: "transient"` tries an outage again sooner than the next regular time.
- Small draws a scene picked from the weather code, medium the next 12 hours as a curve.
