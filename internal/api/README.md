# api

The huma server every operation registers on, its OpenAPI document (`/api/openapi`) and the auth middleware.

- Credentials: a bearer token (`Authorization: Bearer pc_…`) or the `popcan_session` cookie. Cookie-authenticated requests other than GET and HEAD must carry `X-Popcan: 1` (CSRF), or get 403.
- Operations are private by default; `Public(op)` opts out, `Scoped(op, scope)` requires the scope for API tokens (the owner session has every scope).
- `Err` maps the contracts' errors to HTTP problems; unknown errors become a 500 without detail (SEC-3).
- `RequestFrom(ctx)` gives the host, scheme and user agent a handler needs (passkey relying party, cookies).
- `Observe(f)` sees every authenticated request that is not GET or HEAD after it ran: the principal, the operation id, the first path parameter and the status. It never sees bodies. The audit log subscribes here.
