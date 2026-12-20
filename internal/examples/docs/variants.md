# Variants

For a new widget or page, or a new look of one, propose two or three variants and let the owner choose:

```
variants_propose { module: "weather-now", variants: [ { note: "Scene and number", files: [...] }, { note: "Curve of the day", files: [...] } ], fixture: { "sources": { "forecast": { "data": ... } } } }
```

- Each variant is the module's whole set of files you change, kept apart from your draft. Variants should differ in layout or picture, not only in colour.
- Each is described and drawn from the fixture alone: its widgets in every size they declare and its pages (at most four of each). No source runs, nothing is fetched, and the database is a scratch copy filled by the fixture's `sql`; a page is opened with the fixture's `params` for it, e.g. `"params": { "all": { "order": "old" } }`. The fixture is the module's `fixture.json` unless you give one.
- The owner sees them side by side on a card and taps one. The chosen variant becomes your draft of the module and the others are deleted; you then test and apply it as any draft. You never pick a variant yourself.
- Leave the module's draft alone until the owner chose: a choice made after you changed it is refused, so that nothing you did is lost. Propose again instead.
- variants_list shows the variants waiting and the last one chosen. A set stops waiting after a week.
