-- name: GetWeather :one
SELECT * FROM weather_cache WHERE place = ?;

-- name: PutWeather :exec
INSERT INTO weather_cache (place, body, modified, fetched_at, expires_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(place) DO UPDATE SET body = excluded.body, modified = excluded.modified, fetched_at = excluded.fetched_at, expires_at = excluded.expires_at;

-- name: DropOtherWeather :exec
DELETE FROM weather_cache WHERE place != ?;
