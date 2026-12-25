package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func setup(t *testing.T) (*Service, *store.Store, string, *clock) {
	t.Helper()
	data := t.TempDir()
	st, err := store.Open(t.Context(), storetest.In(t, data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	return New(st.DB, st.Q, data, c.now), st, data, c
}

func TestCreateListRestore(t *testing.T) {
	t.Parallel()
	svc, st, data, c := setup(t)
	own := popcanOf(t, svc)
	ctx := t.Context()
	if err := os.WriteFile(filepath.Join(data, nameKey), []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(data, "skills", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(data, "skills", "a.md"), []byte("skill"), 0o600)
	_ = os.WriteFile(filepath.Join(data, "skills", ".git", "HEAD"), []byte("ref"), 0o600)
	_ = os.Symlink("/etc/passwd", filepath.Join(data, "skills", "link"))
	if _, err := st.DB.ExecContext(ctx, "INSERT INTO settings (key, value, updated_at) VALUES ('server.name', 'before', 1)"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO tel_accounts (id, provider, name, account, hook_id, created_at) VALUES ('ta_1', 'sip', 'Home', 'x', 'h', 1)",
		"INSERT INTO tel_lines (id, account_id, number, label, accent, caps, created_at) VALUES ('tl_1', 'ta_1', '+15550101', 'Home', 'ok', '[]', 1)",
		"INSERT INTO tel_calls (id, line_id, peer, direction, status, at, media) VALUES ('tc_old', 'tl_1', '+15550142', 'in', 'voicemail', 1, 'voicemail'), ('tc_gone', 'tl_1', '+15550142', 'in', 'missed', 1, '')",
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	it, err := own.CreateNow(ctx)
	if err != nil || it.Status != "done" || it.Size == 0 {
		t.Fatalf("%+v %v", it, err)
	}
	if strings.Join(it.Parts, ",") != "database,stash-key,skills" {
		t.Fatalf("parts %v", it.Parts)
	}
	c.t = c.t.Add(time.Minute)
	second, _ := own.CreateNow(ctx)
	l, err := own.List(ctx, "", 1)
	if err != nil || len(l.Items) != 1 || l.Items[0].ID != second.ID || l.Next == "" {
		t.Fatalf("%+v %v", l, err)
	}
	l2, _ := own.List(ctx, l.Next, 1)
	if len(l2.Items) != 1 || l2.Items[0].ID != it.ID {
		t.Fatalf("page 2 %+v", l2)
	}

	r, err := own.back(ctx, it.ID)
	if err != nil || !r.NeedsRestart {
		t.Fatalf("%+v %v", r, err)
	}
	if own.pendingID() != it.ID {
		t.Fatal("no pending restore")
	}
	if _, err := os.Lstat(filepath.Join(data, "restore", "skills", "link")); err == nil {
		t.Fatal("symlink archived")
	}
	if _, err := st.DB.ExecContext(ctx, "UPDATE settings SET value = 'after' WHERE key = 'server.name'"); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	_ = os.WriteFile(filepath.Join(data, nameKey), []byte("new"), 0o600)
	audio := func(dir, name string) string {
		b, _ := os.ReadFile(filepath.Join(data, dir, "calls", name))
		return string(b)
	}
	for _, name := range []string{"tc_new.wav", "tc_old.wav", "tc_gone.wav", "notes.txt"} {
		if err := errors.Join(os.MkdirAll(filepath.Join(data, "calls"), 0o700), os.WriteFile(filepath.Join(data, "calls", name), []byte(name), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(data, nameKey), "new")
	id, err := ApplyPending(data)
	if err != nil || id != it.ID {
		t.Fatalf("apply %q %v", id, err)
	}
	if b, _ := os.ReadFile(filepath.Join(data, nameKey)); string(b) != "k" {
		t.Fatalf("key %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "restore.previous", nameKey)); string(b) != "new" {
		t.Fatal("previous key not kept")
	}
	for _, name := range []string{"tc_new.wav", "tc_gone.wav"} {
		if audio("restore.previous", name) != name || audio("", name) != "" {
			t.Fatal("audio the restored database does not know is not with the previous one", name)
		}
	}
	for _, name := range []string{"tc_old.wav", "notes.txt"} {
		if audio("", name) != name || audio("restore.previous", name) != "" {
			t.Fatal("a second copy would outlive the call", name)
		}
	}
	st2, err := store.Open(ctx, filepath.Join(data, nameDB))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	var v string
	if err := st2.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'server.name'").Scan(&v); err != nil || v != "before" {
		t.Fatalf("restored value %q %v", v, err)
	}
	if id, err := ApplyPending(data); err != nil || id != "" {
		t.Fatal("applied twice")
	}
}

type signIns struct{ at time.Time }

func (s signIns) SignedInAt(context.Context, string) (time.Time, error) { return s.at, nil }
