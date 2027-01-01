package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/workspace"
)

func builtAt(t *testing.T, data string) *App {
	t.Helper()
	a, err := Build(t.Context(), config.Config{DataDir: data, Listen: ":0"}, filepath.Join(data, "popcan.db"), store.NopLogger(), WithBackupEngine(enginetest.NewFake()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if err := a.Surfaces.Own.EnsureKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.Surfaces.Own.SetPhone(nil)
	return a
}

func do(t *testing.T, a *App, all ...string) {
	t.Helper()
	for _, s := range all {
		if _, err := a.Store.DB.ExecContext(t.Context(), s); err != nil {
			t.Fatal(s, err)
		}
	}
}

func rows(t *testing.T, a *App, query string) string {
	t.Helper()
	r, err := a.Store.DB.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := []string{}
	for r.Next() {
		var s string
		if err := r.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

const (
	addApp    = "INSERT INTO server_apps (id, title, plan, wanted, state, since, created_at) VALUES "
	addPerson = "INSERT INTO people (id, name, webauthn_id, created_at) VALUES "
	addJob    = "INSERT INTO server_jobs (id, thing, kind, step, status, actor, started_at) VALUES "
	addSecret = "INSERT INTO stash_entries (id, kind, name, slug, sealed, by_kind, created_at, updated_at) VALUES "
	turnedOn  = "INSERT INTO settings VALUES ('serverapps.enabled', 'true', 1)"
	addKey    = "INSERT INTO device_keys (id, purpose, app, person, name, hash, created_at) VALUES "
	addSess   = "INSERT INTO people_sessions (token_hash, person, created_at, expires_at, used_at) VALUES "
)

// atBackup is a server while an app is changed, with a member and sessions.
func atBackup(t *testing.T, data string) *App {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.In(t, data))
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB.ExecContext(t.Context(), "INSERT INTO owner (id, name, password_hash, webauthn_id, created_at) VALUES (1, 'O', 'x', X'0102', 1) ON CONFLICT (id) DO UPDATE SET webauthn_id = X'0102'")
	if err := errors.Join(err, st.Close()); err != nil {
		t.Fatal(err)
	}
	a := builtAt(t, data)
	do(t, a,
		addApp+"('notes', 'Notes', 'h', 1, 'running', 1, 1), ('gone', 'Gone', 'h', 1, 'running', 1, 1), ('new', 'New', '', 0, 'installing', 1, 1)",
		"INSERT INTO server_app_names VALUES ('notes', 1), ('gone', 1), ('new', 1)",
		"INSERT INTO server_app_page_ports VALUES ('notes', 'mail', 8101)",
		addJob+"('j1', 'app:notes', 'change', 'stop', 'running', 'owner', 1)",
		addSecret+"('s1', 'login', 'a', 'a', X'01', 'owner', 1, 1), ('s2', 'login', 'b', 'b', X'02', 'owner', 1, 1), ('mine', 'login', 'm', 'm', X'03', 'owner', 1, 1)",
		"INSERT INTO server_app_secrets VALUES ('notes', 'KEY', 's1'), ('gone', 'KEY', 's2')",
		addPerson+"('anna', 'Anna', X'01', 1), ('ben', 'Ben', X'02', 1)",
		addSess+"('sa', 'anna', 1, 9999999999, 1), ('sb', 'ben', 1, 9999999999, 1)",
		"INSERT INTO sessions VALUES ('o1', 1, 9999999999, ''), ('o2', 1, 9999999999, '')",
		"INSERT INTO door_sessions VALUES ('d1', 'notes', 'o1', NULL, 1, 1), ('d2', 'notes', NULL, 'sa', 1, 1)",
		addKey+"('kept', 'app', 'notes', NULL, 'Phone', 'h1', 1), ('ended', 'app', 'notes', 'anna', 'Lost', 'h2', 1)",
		"INSERT INTO door_key VALUES (1, 'then')", "INSERT INTO door_cookies VALUES ('notes', 'sid')", "INSERT INTO door_paths VALUES ('notes', 'sid', '/i')",
		addSecret+"('k1', 'login', 'k', 'k', X'05', 'owner', 1, 1)",
		"INSERT INTO storage_places (id, name, kind, state, created_at) VALUES ('here', 'Home', 'own', 'ready', 1), ('there', 'There', 'outside', 'ready', 1)",
		"INSERT INTO storage_buckets (name, app, slot, state, storage, bucket, created_at) VALUES ('notes-files', 'notes', 'files', 'ready', 'here', 'notes-files', 1)",
		"INSERT INTO storage_keys (id, secret, kind, app, rights, created_at) VALUES ('PC1', 'k1', 'app', 'notes', '[]', 1)",
	)
	return a
}

func applied(t *testing.T, data string, a *App) *App {
	t.Helper()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	return builtAt(t, data)
}

func TestARestoreLeavesServerAppsAndPeopleAsTheyAre(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	a := atBackup(t, data)
	put := func(text string) string {
		t.Helper()
		tree, err := a.Agents.Skills.PutServerFiles(t.Context(), "notes", map[string]string{workspace.ComposeFile: text}, nil, "Owner")
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	put("one")
	id := backedUp(t, a).ID
	runs := put("two")
	put("three")
	do(t, a,
		turnedOn, "UPDATE server_jobs SET status = 'done', ended_at = 5",
		"UPDATE door_key SET key = 'now'", "INSERT INTO door_cookies VALUES ('notes', 'later')", "INSERT INTO door_paths VALUES ('notes', 'sid', '/later')", "UPDATE server_apps SET port = 8100 WHERE id = 'notes'",
		"UPDATE server_app_page_ports SET port = 8105",
		"UPDATE server_apps SET plan = 'h2' WHERE id = 'notes'",
		"DELETE FROM server_app_secrets WHERE app = 'gone'", "DELETE FROM server_apps WHERE id = 'gone'", "DELETE FROM stash_entries WHERE id = 's2'",
		"UPDATE stash_entries SET sealed = X'11' WHERE id = 's1'",
		addApp+"('later', 'Later', 'h', 1, 'running', 9, 9)", "INSERT INTO server_app_names VALUES ('later', 1)", "INSERT INTO server_app_page_ports VALUES ('later', 'feeds', 8101)",
		addSecret+"('s3', 'login', 'c', 'c', X'04', 'owner', 1, 1)", "INSERT INTO server_app_secrets VALUES ('later', 'KEY', 's3')",
		"DELETE FROM people WHERE id = 'ben'", "DELETE FROM people_sessions WHERE token_hash = 'sa'",
		addSess+"('sa2', 'anna', 1, 9999999999, 1)",
		"DELETE FROM sessions WHERE token_hash = 'o1'",
		"DELETE FROM device_keys WHERE id = 'ended'", addKey+"('later', 'app', 'later', NULL, 'Tablet', 'h3', 1)",
		"INSERT INTO oidc_keys VALUES (1, X'01', X'02', 'me', 1)", "INSERT INTO people_names VALUES ('anna')", "UPDATE people SET login = 'anna' WHERE id = 'anna'",
		"INSERT INTO server_app_sign_ins (app, state, open, at) VALUES ('notes', 'on', 1, 1)", "INSERT INTO server_app_settings VALUES ('notes', 'books', 'done', 1)",
		"INSERT INTO app_posts (id, app, kind, person, hash, at) VALUES ('since', 'notes', 'message', '', 'h', unixepoch())", "INSERT INTO app_post_readers VALUES ('notes', 'anna')", "INSERT INTO app_post_addresses VALUES ('notes', 'a@example.com', 'anna')",
		"INSERT INTO app_post_places VALUES ('notes', 'phone')", "INSERT INTO app_post_ways (app, kind, state) VALUES ('notes', 'mail', 'working')", "INSERT INTO app_post_counts VALUES ('notes', unixepoch() / 3600, 2, 3)",
		"UPDATE server_apps SET steps_seen_at = 5 WHERE id = 'notes'",
		"UPDATE storage_buckets SET storage = 'there', bucket = 'notes-x', gen = 2", "UPDATE stash_entries SET sealed = X'15' WHERE id = 'k1'",
		"INSERT INTO storage_moves (id, bucket, from_storage, from_bucket, to_storage, to_bucket, step, old, began_at, step_at) VALUES ('m', 'notes-files', 'here', 'notes-files', 'there', 'notes-x', 'open', 'there', 1, 1)",
		"UPDATE stash_entries SET name = 'changed', slug = 'other' WHERE id = 'mine'", "UPDATE stash_entries SET slug = 'm' WHERE id = 's3'",
	)
	putBack(t, a, id)
	a = applied(t, data, a)
	for query, want := range map[string]string{
		"SELECT id || ':' || plan || ':' || state FROM server_apps":                                       "later:h:running new::installing notes:h2:running",
		"SELECT value FROM settings WHERE key = 'serverapps.enabled'":                                     "true",
		"SELECT app FROM server_app_names":                                                                "gone later new notes",
		"SELECT status FROM server_jobs":                                                                  "done",
		"SELECT id FROM people":                                                                           "anna",
		"SELECT token_hash FROM people_sessions":                                                          "sa2",
		"SELECT token_hash FROM sessions":                                                                 "o2",
		"SELECT id FROM device_keys":                                                                      "kept later",
		"SELECT hash FROM door_sessions":                                                                  "",
		"SELECT key FROM door_key":                                                                        "now",
		"SELECT name FROM door_cookies":                                                                   "later sid",
		"SELECT path FROM door_paths":                                                                     "/i /later",
		"SELECT id FROM server_apps WHERE port = 8100":                                                    "notes",
		"SELECT app || ':' || service || ':' || port FROM server_app_page_ports":                          "later:feeds:8101 notes:mail:8105",
		"SELECT id || ':' || hex(sealed) FROM stash_entries WHERE id IN ('s1','s2','s3')":                 "s1:11 s3:04",
		"SELECT id FROM stash_entries WHERE slug LIKE 'm-%'":                                              "s3",
		"SELECT name FROM stash_entries WHERE id = 'mine'":                                                "m",
		"SELECT id FROM storage_places":                                                                   "here there",
		"SELECT storage || ':' || bucket || ':' || gen || ':' || closed FROM storage_buckets":             "there:notes-x:2:",
		"SELECT k.id || ':' || hex(s.sealed) FROM storage_keys k JOIN stash_entries s ON s.id = k.secret": "PC1:15",
		"SELECT hex(key) || ':' || owner FROM oidc_keys":                                                  "01:me",
		"SELECT p.login || ':' || n.name FROM people p, people_names n":                                   "anna:anna",
		"SELECT s.app || ':' || s.state || ':' || s.open || ':' || t.name FROM server_app_sign_ins s JOIN server_app_settings t USING (app)":                                                                                                                                                                           "notes:on:1:books",
		"SELECT p.id || ':' || r.person || ':' || a.person || ':' || l.place || ':' || w.state || ':' || c.left_out FROM app_posts p JOIN app_post_readers r USING (app) JOIN app_post_addresses a USING (app) JOIN app_post_places l USING (app) JOIN app_post_ways w USING (app) JOIN app_post_counts c USING (app)": "since:anna:anna:phone:working:3",
		"SELECT id || ':' || step FROM storage_moves":                                "m:open",
		"SELECT id || ':' || steps_seen_at FROM server_apps WHERE steps_seen_at > 0": "notes:5",
	} {
		if got := rows(t, a, query); got != want {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
	for tree, want := range map[string]string{runs: "two", "": "three"} {
		if f, err := a.Agents.Skills.ServerFiles("notes", tree); err != nil || f[workspace.ComposeFile] != want {
			t.Errorf("%q: %v %v, want %q", tree, f, err, want)
		}
	}
	do(t, a, addPerson+"('cleo', 'Cleo', X'05', 1)")
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if a = builtAt(t, data); rows(t, a, "SELECT id FROM people") != "anna cleo" {
		t.Error("the next start settled the restore again")
	}
}

func TestARestoreOnAnotherServerStartsNoApps(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	a := atBackup(t, data)
	do(t, a, turnedOn)
	id := backedUp(t, a).ID
	do(t, a, "DELETE FROM settings WHERE key = 'serverapps.enabled'", "UPDATE owner SET webauthn_id = X'0909'", "DELETE FROM server_app_secrets", "DELETE FROM server_apps", "DELETE FROM server_app_names", "DELETE FROM people", "DELETE FROM storage_buckets", "DELETE FROM storage_places", "DELETE FROM storage_keys")
	putBack(t, a, id)
	a = applied(t, data, a)
	for query, want := range map[string]string{
		"SELECT id || ':' || state || ':' || wanted FROM server_apps": "gone:stopped:0 new:draft:0 notes:stopped:0",
		"SELECT status || ':' || code FROM server_jobs":               "failed:restored",
		"SELECT id FROM people":                                       "anna ben",
		"SELECT value FROM settings WHERE key = 'serverapps.enabled'": "",
		"SELECT token_hash FROM people_sessions":                      "",
		"SELECT id FROM device_keys":                                  "",
		"SELECT hash FROM door_sessions":                              "",
		"SELECT key FROM door_key":                                    "",
		"SELECT name FROM door_cookies":                               "sid",
		"SELECT path FROM door_paths":                                 "/i",
		"SELECT app || ':' || port FROM server_app_page_ports":        "notes:8101",
		"SELECT id FROM stash_entries":                                "k1 mine s1 s2",
		"SELECT storage || ':' || closed FROM storage_buckets":        "here:unseen",
		"SELECT id || ':' || secret FROM storage_keys":                "PC1:k1",
	} {
		if got := rows(t, a, query); got != want {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
}

func TestADatabaseThatIsBrokenDoesNotKeepARestoreFromStarting(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	a := atBackup(t, data)
	do(t, a, turnedOn)
	putBack(t, a, backedUp(t, a).ID)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	before, err := filepath.Glob(filepath.Join(data, "*", "popcan.db"))
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	if err := os.WriteFile(before[0], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a = builtAt(t, data)
	if got := rows(t, a, "SELECT value FROM settings WHERE key = 'serverapps.enabled'"); got != "" {
		t.Error("the backup turned server apps on:", got)
	}
}
