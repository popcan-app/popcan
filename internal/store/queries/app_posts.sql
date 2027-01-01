-- name: AppPostAdd :exec
INSERT INTO app_posts (id, app, kind, person, address, title, body, code, link, link_kind, risk, important, hash, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: AppPostAgain :many
UPDATE app_posts SET times = times + 1, at = sqlc.arg(now), read_at = 0
WHERE id = (
  SELECT p.id FROM app_posts p
  WHERE p.app = sqlc.arg(app) AND p.hash = sqlc.arg(hash) AND p.person = sqlc.arg(person) AND p.address = sqlc.arg(address) AND p.at > sqlc.arg(since)
  ORDER BY p.at DESC LIMIT 1
)
RETURNING id;

-- name: AppPostForOwner :one
SELECT * FROM app_posts WHERE id = ? AND (person = '' OR kind = 'mail');

-- name: AppPostsForOwner :many
SELECT * FROM app_posts
WHERE (person = '' OR kind = 'mail')
  AND (CAST(sqlc.arg(app) AS TEXT) = '' OR app = sqlc.arg(app))
  AND (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = sqlc.arg(kind))
  AND at >= sqlc.arg(from_at) AND at < sqlc.arg(until_at)
  AND (at < sqlc.arg(before_at) OR (at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: AppPostForPerson :one
SELECT * FROM app_posts WHERE app_posts.id = sqlc.arg(id) AND app_posts.person = sqlc.arg(person)
  AND EXISTS (SELECT 1 FROM people_apps a WHERE a.person = app_posts.person AND a.app = app_posts.app);

-- name: AppPostsForPerson :many
SELECT * FROM app_posts WHERE app_posts.person = sqlc.arg(person)
  AND EXISTS (SELECT 1 FROM people_apps a WHERE a.person = app_posts.person AND a.app = app_posts.app)
  AND (app_posts.at < sqlc.arg(before_at) OR (app_posts.at = sqlc.arg(before_at) AND app_posts.id < sqlc.arg(before_id)))
ORDER BY app_posts.at DESC, app_posts.id DESC
LIMIT sqlc.arg(lim);

-- name: AppPostRead :execrows
UPDATE app_posts SET read_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND person = sqlc.arg(person) AND read_at = 0;

-- name: AppPostsRead :execrows
UPDATE app_posts SET read_at = sqlc.arg(now)
WHERE app = sqlc.arg(app) AND person = '' AND at >= sqlc.arg(from_at) AND at < sqlc.arg(until_at) AND read_at = 0
  AND important = 0 AND NOT (kind = 'mail' AND (code != '' OR link_kind IN ('confirm', 'magic', 'reset')));

-- name: AppPostsUnread :one
SELECT COUNT(*) FROM app_posts
WHERE app = sqlc.arg(app) AND person = '' AND at >= sqlc.arg(from_at) AND at < sqlc.arg(until_at) AND read_at = 0
  AND important = 0 AND NOT (kind = 'mail' AND (code != '' OR link_kind IN ('confirm', 'magic', 'reset')));

-- name: AppPostsKept :one
SELECT
  COUNT(DISTINCT CASE WHEN at > sqlc.arg(hour_at) THEN hash END) AS hour,
  COUNT(DISTINCT CASE WHEN at >= sqlc.arg(day_at) THEN hash END) AS day,
  COUNT(DISTINCT CASE WHEN at >= sqlc.arg(day_at) AND kind = 'mail' AND (code != '' OR link_kind IN ('confirm', 'magic', 'reset')) THEN hash END) AS needed,
  COUNT(DISTINCT CASE WHEN at >= sqlc.arg(day_at) AND important = 1 THEN hash END) AS important
FROM app_posts WHERE app = sqlc.arg(app) AND at >= min(sqlc.arg(hour_at), sqlc.arg(day_at));

-- name: AppPostDelete :execrows
DELETE FROM app_posts WHERE id = ?;

-- name: AppPostShown :execrows
UPDATE app_posts SET shown_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND person != '' AND kind = 'mail';

-- name: AppPostsOfStranger :many
SELECT id FROM app_posts WHERE app = ? AND address = ? AND person = '?' ORDER BY id;

-- name: AppPostsWhose :execrows
UPDATE app_posts SET person = sqlc.arg(person) WHERE app = sqlc.arg(app) AND address = sqlc.arg(address) AND person = '?';

-- name: AppPostsOld :execrows
DELETE FROM app_posts WHERE at < sqlc.arg(before) OR (person = '?' AND at < sqlc.arg(unknown_before));

-- name: AppPostsMany :execrows
DELETE FROM app_posts WHERE id IN (
  SELECT p.id FROM app_posts p WHERE p.app = sqlc.arg(app) AND p.person = sqlc.arg(person) ORDER BY p.at DESC, p.id DESC LIMIT -1 OFFSET sqlc.arg(keep)
);

-- name: AppPostReaders :many
SELECT person FROM app_post_readers WHERE app = ? ORDER BY person;

-- name: AppPostReaderAdd :exec
INSERT INTO app_post_readers (app, person) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: AppPostReadersClear :exec
DELETE FROM app_post_readers WHERE app = ?;

-- name: AppPostAddresses :many
SELECT * FROM app_post_addresses WHERE app = ? ORDER BY address;

-- name: AppPostAddressPut :exec
INSERT INTO app_post_addresses (app, address, person) VALUES (?, ?, ?)
ON CONFLICT (app, address) DO UPDATE SET person = excluded.person;

-- name: AppPostPlaceGet :one
SELECT place FROM app_post_places WHERE app = ?;

-- name: AppPostPlacePut :exec
INSERT INTO app_post_places (app, place) VALUES (?, ?) ON CONFLICT (app) DO UPDATE SET place = excluded.place;

-- name: AppPostWays :many
SELECT * FROM app_post_ways WHERE app = ? ORDER BY kind;

-- name: AppPostWayGet :one
SELECT * FROM app_post_ways WHERE app = ? AND kind = ?;

-- name: AppPostWayPut :exec
INSERT INTO app_post_ways (app, kind, state, why, tried_at) VALUES (sqlc.arg(app), sqlc.arg(kind), sqlc.arg(state), sqlc.arg(why), sqlc.arg(tried_at))
ON CONFLICT (app, kind) DO UPDATE SET state = excluded.state, why = excluded.why,
  tried_at = CASE WHEN excluded.tried_at = 0 THEN tried_at ELSE excluded.tried_at END;

-- name: AppPostWayTried :exec
UPDATE app_post_ways SET tried_at = ? WHERE app = ? AND kind = ?;

-- name: AppPostWayCame :exec
INSERT INTO app_post_ways (app, kind, state, came_at) VALUES (sqlc.arg(app), sqlc.arg(kind), 'working', sqlc.arg(now))
ON CONFLICT (app, kind) DO UPDATE SET state = CASE WHEN state = 'yours' THEN state ELSE 'working' END, why = '', came_at = excluded.came_at;

-- name: AppPostCount :exec
INSERT INTO app_post_counts (app, hour, kept, left_out) VALUES (sqlc.arg(app), sqlc.arg(hour), sqlc.arg(kept), sqlc.arg(left_out))
ON CONFLICT (app, hour) DO UPDATE SET kept = kept + excluded.kept, left_out = left_out + excluded.left_out;

-- name: AppPostCounted :one
SELECT CAST(coalesce(sum(kept), 0) AS INTEGER) AS kept, CAST(coalesce(sum(left_out), 0) AS INTEGER) AS left_out
FROM app_post_counts WHERE app = sqlc.arg(app) AND hour >= sqlc.arg(from_hour) AND hour < sqlc.arg(until_hour);

-- name: AppPostCountsOld :execrows
DELETE FROM app_post_counts WHERE hour < ?;

-- name: InboxPostsOpen :one
SELECT * FROM inbox_items WHERE source = 'app' AND sender_key = ? AND ref = ? AND posts != '' AND done_at = 0 ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: InboxPostsPut :exec
UPDATE inbox_items SET title = sqlc.arg(title), body = sqlc.arg(body), posts = sqlc.arg(posts), created_at = sqlc.arg(created_at), read_at = 0,
  push = CASE WHEN CAST(sqlc.arg(push) AS TEXT) = '' THEN push ELSE sqlc.arg(push) END,
  pushed = CASE WHEN CAST(sqlc.arg(push) AS TEXT) = '' THEN pushed ELSE 0 END
WHERE id = sqlc.arg(id);

-- name: InboxPostsNote :exec
UPDATE inbox_items SET title = ?, body = ?, posts = ? WHERE id = ?;

-- name: InboxPostsWith :many
SELECT * FROM inbox_items WHERE source = 'app' AND sender_key = sqlc.arg(sender_key) AND posts != '' AND instr(posts, sqlc.arg(post)) > 0;

-- name: InboxPostsUnread :many
SELECT * FROM inbox_items WHERE read_at = 0 AND done_at = 0 AND source = 'app' AND posts != '';

-- name: InboxPostsReadRef :exec
UPDATE inbox_items SET read_at = sqlc.arg(now) WHERE source = 'app' AND sender_key = sqlc.arg(sender_key) AND ref = sqlc.arg(ref) AND posts != '' AND read_at = 0;

-- name: InboxPostsOld :exec
DELETE FROM inbox_items WHERE source = 'app' AND posts != '' AND created_at < ?;

-- name: InboxPostsStrangers :many
SELECT * FROM inbox_items WHERE source = 'app' AND posts != '' AND instr(posts, '"to":"') > 0;

-- name: InboxPostsDelete :exec
DELETE FROM inbox_items WHERE id = ?;
