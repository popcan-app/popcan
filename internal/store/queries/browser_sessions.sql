-- name: BrowserSessions :many
SELECT * FROM browser_sessions ORDER BY used_at DESC, profile;

-- name: AddBrowserSession :exec
INSERT INTO browser_sessions (profile, name, run, maker_kind, maker_id, maker_name, keep, created_at, used_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UseBrowserSession :exec
UPDATE browser_sessions SET used_at = ?, keep = ?, run = ? WHERE profile = ?;

-- name: KeepBrowserSession :exec
UPDATE browser_sessions SET keep = ?, run = '', by_owner = 1 WHERE profile = ?;

-- name: EndBrowserSession :exec
UPDATE browser_sessions SET removing = 1 WHERE profile = ?;

-- name: DropBrowserSession :exec
DELETE FROM browser_sessions WHERE profile = ?;
