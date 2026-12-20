# examples

The catalogue of finished widget modules and pages that agents copy from, and the short docs they read (DECISIONS 217). Everything is embedded: `catalogue/<kind>/<id>/` (`kind` is `widget` or `page`) holds `README.md`, `meta.json` (`title`, `summary`, `tags`), `index.tsx`, `test.ts` and `fixture.json`, and may hold more files such as `pages/*.tsx`; `docs/<topic>.md` holds the docs.

- `All`, `Get` (a copy, `ErrNotFound`), `Search(query, kind, limit)` (tags weigh most, then id and title, summary, code; at most `MaxResults`), `Topics` and `Doc`.
- `Example.Module()` is what an agent saves: the files without `README.md` and `meta.json`.
- An entry without one of the five files, with a bad or repeated id or an empty meta stops the package from loading; `examples_test.go` checks that on a broken tree.
- `catalogue_test.go` is the gate of the catalogue: every example passes `skills.CheckProblems` with no problem, its own `test.ts`, and draws every size of every widget from its `fixture.json` through `skills.DrawFixture`. It needs `tsc`, as the rest of `make check`.
- Examples reach only public APIs without keys. Actions read the module's own `db`; the fixture's `sql` fills a scratch database.
- They are served by `internal/toolbox` (`examples_search`, `examples_get`, `docs_get`, `popcan://examples/{id}`) and appear read-only to agents under `.popcan/examples/` of the workspace.
