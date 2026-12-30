-- name: ListPublishable :many
SELECT p.name, p.version, p.title, p.description, p.functions, p.hosts, p.bookings, p.shared, p.secret_fields, p.built_at,
  CAST(COALESCE(s.version, '') AS TEXT) AS published_version, CAST(COALESCE(s.functions, '[]') AS TEXT) AS published_functions, CAST(COALESCE(s.hosts, '[]') AS TEXT) AS published_hosts,
  CAST(COALESCE(s.bookings, '{}') AS TEXT) AS published_bookings, CAST(COALESCE(s.ask, 0) AS INTEGER) AS ask, CAST(COALESCE(s.published_at, 0) AS INTEGER) AS published_at
FROM public_pages p LEFT JOIN published_pages s ON s.name = p.name ORDER BY p.name;

-- name: PublishPage :exec
INSERT INTO published_pages (name, version, title, description, script, server, functions, hosts, bookings, ask, published_at, packages) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET version = excluded.version, title = excluded.title, description = excluded.description, script = excluded.script,
  server = excluded.server, functions = excluded.functions, hosts = excluded.hosts, bookings = excluded.bookings, ask = excluded.ask, published_at = excluded.published_at,
  packages = excluded.packages;

-- name: PublishedState :one
SELECT version, functions, hosts, bookings, ask, asked, asked_item FROM published_pages WHERE name = ?;

-- name: ListPublishedStates :many
SELECT s.name, s.asked, CAST(p.version <> s.version AS INTEGER) AS changed FROM published_pages s JOIN public_pages p ON p.name = s.name
WHERE p.version <> s.version OR s.asked <> '' ORDER BY s.name;

-- name: SetPageAsk :execrows
UPDATE published_pages SET ask = ? WHERE name = ?;

-- name: SetPageAsked :exec
UPDATE published_pages SET asked = ?, asked_item = ? WHERE name = ?;

-- name: WithdrawPage :execrows
DELETE FROM published_pages WHERE name = ?;

-- name: IsPublished :one
SELECT COUNT(*) FROM published_pages WHERE name = ?;

-- name: PublishedAt :one
SELECT published_at FROM published_pages WHERE name = ?;

-- name: PublishedScript :one
SELECT script FROM published_pages WHERE name = ? AND version = ?;

-- name: PublishedServer :one
SELECT version, server, functions, hosts, bookings FROM published_pages WHERE name = ?;

-- name: ListPageLinks :many
SELECT * FROM page_links ORDER BY created_at, id;

-- name: AddPageLink :exec
INSERT INTO page_links (id, page, path, key_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: CountPageLinks :one
SELECT COUNT(*) FROM page_links WHERE page = ?;

-- name: PathTaken :one
SELECT COUNT(*) FROM page_links WHERE path = ?;

-- name: DeletePageLink :execrows
DELETE FROM page_links WHERE id = ? AND page = ?;

-- name: DropEndedPageLinks :exec
DELETE FROM page_links WHERE expires_at > 0 AND expires_at <= sqlc.arg(now);

-- name: PageAtPath :one
SELECT p.name, p.version, p.title, p.description FROM page_links l JOIN published_pages p ON p.name = l.page
WHERE l.path = ? AND l.path <> '' AND (l.expires_at = 0 OR l.expires_at > sqlc.arg(now));

-- name: PageAtKey :one
SELECT p.name, p.version, p.title, p.description FROM page_links l JOIN published_pages p ON p.name = l.page
WHERE l.key_hash = ? AND l.key_hash <> '' AND (l.expires_at = 0 OR l.expires_at > sqlc.arg(now));

-- name: PublishedTitle :one
SELECT title FROM published_pages WHERE name = ?;
