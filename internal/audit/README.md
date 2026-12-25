# audit

The audit log: one row per authenticated API request that changes something (any method but GET and HEAD), whoever made it — the owner's session, an API token (`token:<id>`), the built-in agent or a task through its token. It subscribes to `api.Server.Observe`.

Guarantees:

- A row holds the time, the actor, the operation id, the first path parameter and the HTTP status. Never a body, a query or a header (SEC-3), except that an app's copy is named with its Android profile, `com.example.shop@10`. Actor, action and target are kept only when they are at most 100 characters of `[A-Za-z0-9._:-]`; anything else, a mail address too, is stored empty.
- Rows are kept for one year (`KeepFor`); `Prune` deletes older ones and `internal/housekeeping` calls it.
- `audit-list` pages newest first, at most 200 rows a page; `audit-export` streams every row (up to a million) oldest first as JSON lines and ends with a trailer line `{"trailer": {...}}` holding the count, the SHA-256 of the lines before it and an Ed25519 signature of that digest by the server's audit key. `Verify` checks a trailer.
- Both operations are for the owner's session only.
