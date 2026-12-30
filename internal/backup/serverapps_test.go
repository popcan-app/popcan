package backup

import (
	"database/sql"
	"errors"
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
