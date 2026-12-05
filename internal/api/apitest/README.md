# apitest

Test helpers for operation packages: an in-memory store, the auth service, an `api.Server`, an owner session (`Owner`) and `Do` for requests with the bearer session. Bearer, not cookie, so tests need no CSRF header; the cookie path is tested in `internal/api` and `internal/app`.
