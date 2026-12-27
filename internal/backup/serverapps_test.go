package backup

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store"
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
