# api

The huma server every operation registers on, its OpenAPI document (`/api/openapi`) and the auth middleware.

- Credentials: a bearer token (`Authorization: Bearer pc_…`) or the `popcan_session` cookie. Cookie-authenticated requests other than GET and HEAD must carry `X-Popcan: 1` (CSRF), or get 403.
- Operations are private by default; `Public(op)` opts out. An operation without a scope is for the owner's session alone and refuses every token, and so does a raw route without one (DECISIONS 255); `Scoped(op, scope)` requires the scope for API tokens (the owner session has every scope).
- `Err` maps the contracts' errors to HTTP problems; unknown errors become a 500 whose body says only "internal error" (SEC-3) and which keeps the cause (`Internal`). A package that answers its own 500 text uses `Fail(err, detail)`, which keeps the cause the same way; `LogInternal` logs it for a raw handler. Every operation registered through `Register` that answers 500 logs `api: internal error` at ERROR with the operation id and the cause's text (at most 300 bytes) on the logger `SetLogger` gives (the server's); other statuses are not logged.
- `RequestFrom(ctx)` gives the host, scheme, user agent and visitor a handler needs (passkey relying party, cookies, counting sign-ins).
- `Forwarded` is the only reader of `X-Forwarded-Proto` and `X-Forwarded-For`. It takes them from a trusted peer alone, and only the last value, which that peer wrote. `internal/app/hostproxy.go` trusts this host. A request to the owner's own `https://` address (`server.origin`) counts as secure without any header. Without the wrapper no header is believed (DECISIONS 256).
- `Observe(f)` sees every authenticated request that is not GET or HEAD after it ran: the principal, the operation id, the first path parameter and the status. It never sees bodies. The audit log subscribes here.

`Keyed(op)` lets a request without a session or a token through to an operation that checks a key of its own (a widget's picture, DECISIONS 241) and must answer 401 itself when it is not good. A caller that did sign in is checked as everywhere. Every answer of such an operation, a refusal too, starts out as `Cache-Control: private, no-store` and `Referrer-Policy: no-referrer`; the handler may set its own.

`Server.Hide` is applied to every JSON answer that does not go to the owner's own session: it takes out secrets Popcan typed on the phone (DECISIONS 138). `Masked` does the same for data that leaves in another form, before it is drawn. An answer with parts that are plain hashes of its text implements `OwnersOwn`: everyone else gets `ForOthers()`, whose ids are numbers in order, because a mask cannot reach what a hash gives away (DECISIONS 249).

A `lite` token reaches only the operations in `lite.go` (Wallet, Calendar, Contacts), with their scopes, and no raw route; everything else answers 403, so a new operation starts refused (DECISIONS 145).

`Server.Protect` is asked before every operation and raw route for everyone but the owner's own session, with the operation id and the path parameters. `internal/app/services.go` refuses there what belongs to the owner alone: microG, a store without the owner's word and the display of a Google sign-in (DECISIONS 162, 163).
