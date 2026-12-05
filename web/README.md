# @popcan/web

The Popcan panel. React 19 on the vendored `label` kit, strings from the vendored translations, the API through the generated `src/api/api.gen.ts`.

- `src/shell`: the window shell (sidebar with counts, activity zone, toolbar, inspector, status bar), sections and the command palette (⌘K)
- `src/routes.tsx`: one route per section; `src/pages/*`: the pages
- `src/auth`: sign-in, setup and recovery screens
- `src/lib`: router (history API), `useQuery`, WebAuthn helpers
- `src/coverage.ts` and its test: the `docs/COVERAGE.md` check

Pages never fetch outside `src/api`; kit components stay dumb (UI-2), so data, routing and state live here.
