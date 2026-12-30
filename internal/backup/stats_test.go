package backup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/stats"
)

func TestTheStatisticsAreInNoBackupAndOutliveARestore(t *testing.T) {
	r := rigged(t)
	at := filepath.Join(r.data, stats.File)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("before")
	it := r.made()
	write("after")
	if _, err := r.back(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.data, dirStaging, nameDB)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.data, dirStaging, stats.File)); !os.IsNotExist(err) {
		t.Fatalf("the backup holds the statistics: %v", err)
	}
	r.restart()
	if got, err := os.ReadFile(at); err != nil || string(got) != "after" {
		t.Fatalf("%q %v", got, err)
	}
}
