package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAFullDiskTakesOnlyCallsPastTheirLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dir := t.TempDir()
	a := &App{Store: st}
	a.Surfaces.Calls = calls.New(calls.Options{Store: st, Settings: settings.New(st.Q, time.Now, settings.Builtin), Dir: dir, Now: time.Now, Log: store.NopLogger()})
	if err := errors.Join(
		a.Store.Q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: "ta_1", Provider: "sip", Name: "Home", Account: "x", HookID: "h", CreatedAt: 1}),
		a.Store.Q.TelLineUpsert(ctx, db.TelLineUpsertParams{ID: "tl_1", AccountID: "ta_1", Number: "+15550100", Label: "Home", Accent: "ok", Caps: "[]", CreatedAt: 1}),
	); err != nil {
		t.Fatal(err)
	}
	for id, age := range map[string]time.Duration{"tc_old1": 400 * 24 * time.Hour, "tc_new1": time.Hour} {
		if err := a.Store.Q.CallLogInsert(ctx, db.CallLogInsertParams{ID: id, LineID: "tl_1", Direction: "in", Status: "voicemail", At: time.Now().Add(-age).Unix()}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Store.Q.CallLogSetMedia(ctx, db.CallLogSetMediaParams{Media: "voicemail", MediaBytes: 100, Peaks: "[]", ID: id}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".wav"), make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if freed, err := a.shedCalls(ctx); err != nil || freed != 100 {
		t.Fatal(freed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tc_new1.wav")); err != nil {
		t.Fatal("a recording within its limit is gone", err)
	}
	if freed, err := a.shedCalls(ctx); err != nil || freed != 0 {
		t.Fatal("again", freed, err)
	}
}
