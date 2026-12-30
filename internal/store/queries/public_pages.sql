-- name: GetPublicPage :one
SELECT * FROM public_pages WHERE name = ?;

-- name: ListPublicPageVersions :many
SELECT name, version FROM public_pages ORDER BY name;

-- name: PutPublicPage :exec
INSERT INTO public_pages (name, version, title, description, functions, bookings, shared, browser, server, hosts, secret_fields, built_at, packages) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET version = excluded.version, title = excluded.title, description = excluded.description, functions = excluded.functions,
  bookings = excluded.bookings, shared = excluded.shared, browser = excluded.browser, server = excluded.server, hosts = excluded.hosts, secret_fields = excluded.secret_fields, built_at = excluded.built_at,
  packages = excluded.packages;

-- name: DeletePublicPage :exec
DELETE FROM public_pages WHERE name = ?;
