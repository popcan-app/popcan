# Sources

```tsx
export const forecast = source({ every: "30m", retry: "transient" }, async ({ config }) => {
  const r = await fetch(`https://api.example.org/v1/now?city=${config.city}`).then((x) => x.json())
  return { temp: r.temp }
})
```

- `every`: `10m`, `15m`, `30m`, `hourly`, `2h`, `6h`, `daily` or `weekly`. The server spreads sources over the period, so they never all start at once; `daily` and `weekly` may add `around: "HH:MM"` or `window: "service"` (the owner's service time).
- A source is a run: it takes one place of the host's limit of parallel jobs while it runs, and none in between.
- `fetch` reaches only hosts in `meta.hosts` (a source may narrow them with `hosts`), over https, with the server's caps on size, time and count. Start the address with a literal `https://host/`.
- What it returns is kept (at most 256 KiB) and the module's widgets are drawn again. A source runs again at once when its code or the module's settings change.
- A passing failure (an outage, 408, 429, 5xx) is tried again sooner with `retry: "transient"`; the render keeps the last data and sees `stale: true`. Other failures wait for the next regular time; one that fails the same way twice is given to the agent to repair while the widget is on the Overview. `useSource(src).error` says what went wrong.
- Draw every state: `data` undefined before the first load, `stale`, and real data.
