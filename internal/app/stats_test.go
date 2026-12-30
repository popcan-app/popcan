package app

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheStatisticsLieBesideTheDatabase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, Listen: ":0", StatisticsOff: true}
	a, err := Build(t.Context(), cfg, cfg.DatabasePath(), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := os.Stat(filepath.Join(dir, stats.File)); err != nil {
		t.Fatal(err)
	}
	if st, err := a.Stats.Status(t.Context()); err != nil || st.On || st.Off != stats.OffServer {
		t.Fatalf("%+v %v", st, err)
	}
	var tables int
	if err := a.Store.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM sqlite_schema WHERE name LIKE 'stats%'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("%d tables of statistics are in the database that backups copy, %v", tables, err)
	}
}

func TestAServerStartsWithoutItsStatistics(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, stats.File), []byte(strings.Repeat("no database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: dir, Listen: ":0"}
	a, err := Build(t.Context(), cfg, cfg.DatabasePath(), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.Stats != nil {
		t.Fatal("a broken file is used")
	}
	a.Stats.Mark(stats.AgentDay)
}

func TestTheContractKnowsEveryFaultOfThePhone(t *testing.T) {
	t.Parallel()
	f, _ := reflect.TypeFor[fleet.PhoneFault]().FieldByName("Code")
	for _, code := range strings.Split(f.Tag.Get("enum"), ",") {
		if !slices.Contains(ingest.PhoneFaults(), countedFault(code)) {
			t.Errorf("%q is counted as %q, the contract has %v", code, countedFault(code), ingest.PhoneFaults())
		}
	}
}
