package backup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store"
)

// keptApps is there from a restore until KeepApps has settled its server apps and people.
const keptApps = "restore.serverapps"

const ownedSecrets = "SELECT secret FROM %server_app_secrets UNION SELECT secret FROM %server_app_away_secrets UNION SELECT secret FROM %people_logins UNION SELECT secret FROM %storage_places UNION SELECT secret FROM %storage_keys"

// freeSlug renames a password whose slug an entry of the backup has: the data of the app still needs it.
const freeSlug = `CASE WHEN "slug" IN (SELECT slug FROM main.stash_entries) THEN "slug" || '-' || lower(hex(randomblob(4))) ELSE "slug" END`

var appTables = []string{
	"server_apps", "server_app_names", "server_app_plans", "server_app_secrets", "server_jobs", "ways_back", "server_app_versions", "server_app_setups", "server_app_recipes", "server_app_sign_ins", "server_app_settings", "server_app_page_ports",
	"server_apps_away", "server_app_away_secrets",
	"door_cookies", "door_paths", "door_key",
	"oidc_keys", "people", "people_names", "people_passkeys", "people_invites", "people_apps", "people_logins", "people_sessions", "device_keys",
	"storage_places", "storage_buckets", "storage_keys", "storage_moves",
	"disks", "disk_orders", "disk_health",
	"app_posts", "app_post_readers", "app_post_addresses", "app_post_places", "app_post_ways", "app_post_counts",
}

// KeepApps settles the server apps and people after a restore, before anything reads them. A backup holds neither the
// containers nor the data of an app, so on the server it was made on both stay as they were: a job of that time does not go
// on, and who was removed since stays away. On another server its apps are there but do not run, and nobody is signed in.
// Server apps are never on because the backup says so, but an owner who turned them off keeps them off.
// files gets the folders with the workspace of before and of now when the apps stay.
func KeepApps(ctx context.Context, st *store.Store, dataDir string, files func(before, now string)) error {
	file := filepath.Join(dataDir, keptApps)
	if _, err := os.Stat(file); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	conn, err := st.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	prev := filepath.Join(dataDir, dirPrevious)
	before, same, wasOn := false, false, sql.NullString{}
	if _, err := os.Stat(filepath.Join(prev, nameDB)); err == nil {
		if _, err := conn.ExecContext(ctx, "ATTACH ? AS before", "file:"+(&url.URL{Path: filepath.Join(prev, nameDB)}).EscapedPath()+"?mode=ro"); err == nil {
			defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "DETACH before") }()
			before, same = known(ctx, conn)
			_ = conn.QueryRowContext(ctx, "SELECT value FROM before.settings WHERE key = ?", serverapps.Setting).Scan(&wasOn)
		}
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	run := []string{"PRAGMA defer_foreign_keys = ON", "DELETE FROM door_sessions", "DELETE FROM main.settings WHERE value <> 'false' AND key = '" + serverapps.Setting + "'"}
	if same {
		run = append(run, "DELETE FROM sessions WHERE token_hash NOT IN (SELECT token_hash FROM before.sessions)",
			"DELETE FROM push_devices WHERE id NOT IN (SELECT id FROM before.push_devices)",
			"INSERT OR REPLACE INTO push_devices SELECT * FROM before.push_devices WHERE id IN (SELECT id FROM main.push_devices)")
	}
	if before {
		more, err := asBefore(ctx, tx, sameKey(dataDir, prev))
		if err != nil {
			return err
		}
		run = append(run, more...)
	} else {
		run = append(run,
			"UPDATE server_jobs SET status = 'failed', code = 'restored', ended_at = unixepoch() WHERE status = 'running'",
			"UPDATE server_app_setups SET refused = 0, told_job = coalesce((SELECT id FROM server_jobs j WHERE j.thing = 'app:' || server_app_setups.app ORDER BY started_at DESC, rowid DESC LIMIT 1), told_job)",
			"UPDATE server_apps SET wanted = 0, code = '', since = unixepoch(), state = CASE WHEN state = 'removed' THEN state WHEN plan = '' THEN 'draft' ELSE 'stopped' END",
			// The time of a backup is long over, and the owner has to have a chance to say otherwise.
			"UPDATE server_apps_away SET told_at = 0, until = max(until, unixepoch() + days * 86400) WHERE until > 0",
			"DELETE FROM people_sessions",
			"DELETE FROM people_invites",
			"DELETE FROM device_keys",
			"DELETE FROM door_key",
			"DELETE FROM ways_back WHERE kind = 'move' AND machine = ''",
			"UPDATE storage_buckets SET closed = 'unseen' WHERE closed = ''",
			// The list of what changed since is in no backup, so no move goes on and none goes back.
			"UPDATE storage_moves SET step = 'ended', old = '', paused = 0, ended_at = unixepoch() WHERE step NOT IN ('open', 'over', 'ended')",
			"UPDATE storage_moves SET step = 'over', code = '', paused = 0, until_at = 0, step_at = unixepoch() WHERE step = 'open'",
		)
	}
	for _, s := range run {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	if wasOn.Valid {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO main.settings (key, value, updated_at) VALUES (?, ?, unixepoch())", serverapps.Setting, wasOn.String); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if before {
		files(filepath.Join(prev, dirSkills), filepath.Join(dataDir, dirSkills))
	}
	return os.Remove(file)
}

// known says whether the database before the restore tells what is on this machine, and whether the backup is its own.
func known(ctx context.Context, conn *sql.Conn) (before, same bool) {
	var apps bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM main.owner a JOIN before.owner b ON a.webauthn_id = b.webauthn_id),
		EXISTS (SELECT 1 FROM before.server_app_names)`).Scan(&same, &apps)
	return err == nil && (same || apps), err == nil && same
}

func sameKey(dataDir, prev string) bool {
	old, err := os.ReadFile(filepath.Join(prev, nameKey))
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	is, err2 := os.ReadFile(filepath.Join(dataDir, nameKey))
	return err == nil && err2 == nil && bytes.Equal(old, is)
}

func asBefore(ctx context.Context, tx *sql.Tx, readable bool) ([]string, error) {
	of := func(schema string) string { return strings.ReplaceAll(ownedSecrets, "%", schema+".") }
	run := []string{"DELETE FROM stash_entries WHERE id IN (" + of("main") + ")"}
	if readable {
		run = append(run, "DELETE FROM stash_entries WHERE id IN ("+of("before")+")")
	}
	copied := func(table, where string) error {
		cols, err := columns(ctx, tx, table)
		if err == nil {
			run = append(run, "INSERT INTO main."+table+" ("+cols+") SELECT "+strings.Replace(cols, `"slug"`, freeSlug, 1)+" FROM before."+table+where)
		}
		return err
	}
	for _, t := range appTables {
		run = append(run, "DELETE FROM main."+t)
	}
	for _, t := range appTables {
		if err := copied(t, ""); err != nil {
			return nil, err
		}
	}
	if readable {
		if err := copied("stash_entries", " WHERE id IN ("+of("before")+")"); err != nil {
			return nil, err
		}
	}
	return run, nil
}

// columns are those both databases have.
func columns(ctx context.Context, tx *sql.Tx, table string) (string, error) {
	var out sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT group_concat('"' || a.name || '"', ', ') FROM pragma_table_info(?, 'main') a JOIN pragma_table_info(?, 'before') b ON a.name = b.name`, table, table).Scan(&out)
	if err == nil && out.String == "" {
		err = errors.New("the database before the restore has no table " + table)
	}
	return out.String, err
}
