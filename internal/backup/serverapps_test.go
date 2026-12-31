package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAnotherServerKeepsServerAppsOffForAnOwnerWhoTurnedThemOff(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"true": "", "false": "false"} {
		data := t.TempDir()
		st, err := store.Open(t.Context(), filepath.Join(data, nameDB))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		_, err = st.DB.ExecContext(t.Context(), "INSERT INTO settings (key, value, updated_at) VALUES (?, ?, 1)", serverapps.Setting, in)
		if err := errors.Join(err, os.WriteFile(filepath.Join(data, keptApps), nil, 0o600), KeepApps(t.Context(), st, data, func(string, string) {})); err != nil {
			t.Fatal(err)
		}
		value, err := st.Q.GetSetting(t.Context(), serverapps.Setting)
		if want == "" && !errors.Is(err, sql.ErrNoRows) || want != "" && (err != nil || value != want) {
			t.Errorf("%s in the backup: %q %v", in, value, err)
		}
	}
}

func TestASetupRestsOnAnotherServer(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(data, nameDB))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	q := st.Q
	err = errors.Join(
		q.ServerAppSetupPut(t.Context(), db.ServerAppSetupPutParams{App: "notes", Kind: "install", Chat: "chat_1", Now: 1}),
		q.ServerJobCreate(t.Context(), db.ServerJobCreateParams{ID: "sjob_1", Thing: "app:notes", Kind: "install", Step: "check", Data: "{}", Actor: "owner", StartedAt: 2}),
		os.WriteFile(filepath.Join(data, keptApps), nil, 0o600), KeepApps(t.Context(), st, data, func(string, string) {}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if row, err := q.ServerAppSetupGet(t.Context(), "notes"); err != nil || row.ToldJob != "sjob_1" || row.Chat != "chat_1" {
		t.Fatalf("its agent would go on by itself: %+v %v", row, err)
	}
}

const storageRows = `
INSERT INTO storage_places (id, name, kind, state, usual, secret, created_at) VALUES ('sto_a', 'Home', 'own', 'ready', 1, 'sec_a', 1), ('sto_b', 'Cloud', 'outside', 'ready', 0, 'sec_b', 1);
INSERT INTO storage_buckets (name, app, slot, state, storage, bucket, gen, created_at) VALUES ('notes-files', 'notes', 'files', 'ready', 'sto_b', 'there', 2, 1), ('old-files', 'old', 'files', 'ready', 'sto_a', 'old-files', 1, 1);
INSERT INTO storage_keys (id, secret, kind, app, rights, created_at) VALUES ('PCNOW', 'sec_k', 'app', 'notes', '[]', 1);
INSERT INTO storage_moves (id, bucket, from_storage, from_bucket, to_storage, to_bucket, step, old, until_at, began_at, step_at) VALUES
('mov_1', 'notes-files', 'sto_a', 'notes-files', 'sto_b', 'there', 'open', 'there', 99, 1, 1), ('mov_2', 'old-files', 'sto_a', 'old-files', 'sto_b', 'x', 'copy', '', 0, 1, 1)`

func storageState(t *testing.T, st *store.Store) string {
	t.Helper()
	var out string
	err := st.DB.QueryRowContext(t.Context(), `SELECT (SELECT group_concat(name || ' ' || storage || '/' || bucket || ' ' || gen || ' ' || closed, ', ' ORDER BY name) FROM storage_buckets)
		|| ' | ' || (SELECT group_concat(id || ' ' || step || ' ' || old || ' ' || until_at, ', ' ORDER BY id) FROM storage_moves)
		|| ' | ' || (SELECT coalesce(group_concat(id), '') FROM storage_keys) || ' | ' || (SELECT coalesce(group_concat(id, ' ' ORDER BY id), '') FROM storage_places)`).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The files of a storage are those of now, so a backup from before a move must not lead an app back to the old side.
func TestStoragesStayAsTheyAreOnTheirServer(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	owner := "INSERT INTO owner (id, name, webauthn_id, created_at) VALUES (1, 'O', x'01', 1)"
	open := func(file string, rows ...string) *store.Store {
		t.Helper()
		st, err := store.Open(t.Context(), file)
		for _, s := range rows {
			if err == nil {
				_, err = st.DB.ExecContext(t.Context(), s)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if err := os.Mkdir(filepath.Join(data, dirPrevious), 0o700); err != nil {
		t.Fatal(err)
	}
	now := open(filepath.Join(data, dirPrevious, nameDB), owner, storageRows)
	want := storageState(t, now)
	if err := now.Close(); err != nil {
		t.Fatal(err)
	}
	st := open(filepath.Join(data, nameDB), owner,
		"INSERT INTO storage_places (id, name, kind, state, secret, created_at) VALUES ('sto_a', 'Home', 'own', 'ready', 'sec_a', 1), ('sto_gone', 'Gone', 'own', 'ready', 'sec_g', 1)",
		"INSERT INTO storage_buckets (name, app, slot, state, storage, bucket, created_at) VALUES ('notes-files', 'notes', 'files', 'ready', 'sto_a', 'notes-files', 1), ('gone-files', 'gone', 'files', 'ready', 'sto_gone', 'gone-files', 1)",
		"INSERT INTO storage_keys (id, secret, kind, app, rights, created_at) VALUES ('PCTHEN', 'sec_t', 'app', 'notes', '[]', 1)")
	t.Cleanup(func() { _ = st.Close() })
	if err := errors.Join(os.WriteFile(filepath.Join(data, keptApps), nil, 0o600), KeepApps(t.Context(), st, data, func(string, string) {})); err != nil {
		t.Fatal(err)
	}
	if got := storageState(t, st); got != want {
		t.Fatalf("%s\nwant %s", got, want)
	}
}

func TestStoragesOnAnotherServerWaitForALook(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(data, nameDB))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	_, err = st.DB.ExecContext(t.Context(), storageRows)
	if err := errors.Join(err, os.WriteFile(filepath.Join(data, keptApps), nil, 0o600), KeepApps(t.Context(), st, data, func(string, string) {})); err != nil {
		t.Fatal(err)
	}
	want := "notes-files sto_b/there 2 unseen, old-files sto_a/old-files 1 unseen | mov_1 over there 0, mov_2 ended  0 | PCNOW | sto_a sto_b"
	if got := storageState(t, st); got != want {
		t.Fatalf("%s\nwant %s", got, want)
	}
}

func TestABrowserThatWasRemovedStaysAwayAfterARestore(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	device := func(id, endpoint string, words int) string {
		return fmt.Sprintf(`INSERT INTO push_devices (id, endpoint, public_key, secret, user_agent, words, session, session_ends, created_at)
			VALUES ('%s', '%s', x'04', x'01', 'Browser', %d, 's', 99, 1)`, id, endpoint, words)
	}
	open := func(file string, rows ...string) *store.Store {
		t.Helper()
		st, err := store.Open(t.Context(), file)
		for _, s := range append(rows, "INSERT INTO owner (id, name, webauthn_id, created_at) VALUES (1, 'O', x'01', 1)") {
			if err == nil {
				_, err = st.DB.ExecContext(t.Context(), s)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if err := os.Mkdir(filepath.Join(data, dirPrevious), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := open(filepath.Join(data, dirPrevious, nameDB), device("psh_kept", "https://push.example.com/new", 0)).Close(); err != nil {
		t.Fatal(err)
	}
	st := open(filepath.Join(data, nameDB), device("psh_kept", "https://push.example.com/old", 1), device("psh_removed", "https://push.example.com/lost", 1))
	t.Cleanup(func() { _ = st.Close() })
	if err := errors.Join(os.WriteFile(filepath.Join(data, keptApps), nil, 0o600), KeepApps(t.Context(), st, data, func(string, string) {})); err != nil {
		t.Fatal(err)
	}
	all, err := st.Q.PushDevices(t.Context())
	if err != nil || len(all) != 1 || all[0].ID != "psh_kept" || all[0].Endpoint != "https://push.example.com/new" || all[0].Words != 0 {
		t.Fatalf("%+v %v", all, err)
	}
}
