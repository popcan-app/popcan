package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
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
	return New(st.DB, st.Q, data, "test", c.now), st, data, c
}

func TestCreateListRestore(t *testing.T) {
	t.Parallel()
	svc, st, data, c := setup(t)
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
	devs := &FakeDevices{}
	svc.SetDevices(devs)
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
	it, err := svc.Create(ctx, "manual")
	if err != nil || it.Status != "done" || it.Size == 0 {
		t.Fatalf("%+v %v", it, err)
	}
	if strings.Join(it.Parts, ",") != "database,stash-key,skills" || len(it.Devices)+len(devs.Single) != 0 {
		t.Fatalf("parts %v devices %v", it.Parts, it.Devices)
	}
	if info, err := os.Stat(svc.file(it.ID)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("archive mode %v %v", info, err)
	}
	c.t = c.t.Add(time.Minute)
	if _, err := svc.Create(ctx, "bogus"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	second, _ := svc.Create(ctx, "manual")
	l, err := svc.List(ctx, OfAll, "", 1)
	if err != nil || len(l.Items) != 1 || l.Items[0].ID != second.ID || l.Next == "" {
		t.Fatalf("%+v %v", l, err)
	}
	l2, _ := svc.List(ctx, OfAll, l.Next, 1)
	if len(l2.Items) != 1 || l2.Items[0].ID != it.ID {
		t.Fatalf("page 2 %+v", l2)
	}

	r, err := svc.Restore(ctx, it.ID, RestoreRequest{})
	if err != nil || !r.NeedsRestart || r.DevicesSkipped || len(devs.Restored) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if svc.Pending() != it.ID {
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

func TestRestoreWithoutDevicesAndCancel(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	it, _ := svc.Create(t.Context(), "manual")
	r, err := svc.Restore(t.Context(), it.ID, RestoreRequest{})
	if err != nil || r.DevicesSkipped {
		t.Fatalf("%+v %v", r, err)
	}
	if err := svc.CancelRestore(); err != nil || svc.Pending() != "" {
		t.Fatal("cancel")
	}
	if _, err := os.Stat(filepath.Join(data, "restore")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("staging left")
	}
}

func TestFinishedHook(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	var done, failed []string
	svc.OnFinished(func(_ context.Context, id string) { done = append(done, id) })
	svc.OnFailure(func(_ context.Context, id, _ string) { failed = append(failed, id) })
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || len(done) != 1 || done[0] != it.ID || len(failed) != 0 {
		t.Fatal(err, done, failed)
	}
	svc.lim = Limits{Entries: 10, Bytes: 10}
	if _, err := svc.Create(t.Context(), "manual"); err != nil || len(done) != 1 || len(failed) != 1 {
		t.Fatal(err, done, failed)
	}
}

func TestAFailedBackup(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	svc.lim = Limits{Entries: 10, Bytes: 10}
	var got []string
	svc.OnFailure(func(_ context.Context, id, code string) { got = append(got, code) })
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || it.Status != "failed" || it.Error != "too-large" || len(got) != 1 {
		t.Fatalf("%+v %v %v", it, err, got)
	}
	if _, _, err := svc.Open(t.Context(), it.ID); !errors.Is(err, ErrNotDone) {
		t.Fatal(err)
	}
	if _, err := svc.Restore(t.Context(), it.ID, RestoreRequest{}); !errors.Is(err, ErrNotDone) {
		t.Fatal(err)
	}
	if _, err := os.Stat(svc.file(it.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed archive left behind")
	}
}

func TestTooLarge(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	svc.lim = Limits{Entries: 10, Bytes: 10}
	it, _ := svc.Create(t.Context(), "manual")
	if it.Error != "too-large" {
		t.Fatalf("%+v", it)
	}
}

func TestScheduleAndPrune(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	tests := []struct {
		at   time.Time
		want bool
	}{
		{c.t.Add(30 * time.Minute), false},
		{time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 12, 5, 18, 30, 0, 0, time.UTC), false},
		{time.Date(2026, 12, 6, 18, 1, 0, 0, time.UTC), true},
		{time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC), false},
	}
	for i, tt := range tests {
		c.t = tt.at
		ran, err := svc.Tick(ctx, "0 18 * * *", Keep{2, 2})
		if err != nil || ran != tt.want {
			t.Fatalf("step %d: ran %v err %v", i, ran, err)
		}
	}
	l, _ := svc.List(ctx, OfAll, "", 50)
	if len(l.Items) != 2 {
		t.Fatalf("kept %d", len(l.Items))
	}
	if ran, _ := svc.Tick(ctx, "not a schedule", Keep{2, 2}); ran {
		t.Fatal("invalid schedule ran")
	}
	st := svc.Status(ctx, "0 18 * * *", Keep{2, 2})
	if !st.ScheduleValid || st.Count != 2 || st.Next != time.Date(2026, 12, 9, 18, 0, 0, 0, time.UTC).Unix() || st.Last == nil {
		t.Fatalf("%+v", st)
	}
}

func archive(t testing.TB, entries map[string][]byte, order []string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range order {
		b := entries[name]
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg})
		_, _ = tw.Write(b)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

var sqliteHead = []byte("SQLite format 3\x00rest")

func TestExtractRejects(t *testing.T) {
	t.Parallel()
	good, _ := json.Marshal(Manifest{Format: Format, ID: "bk_x"})
	older, _ := json.Marshal(Manifest{Format: Format - 1, ID: "bk_x"})
	newer, _ := json.Marshal(Manifest{Format: Format + 1, ID: "bk_x"})
	tests := []struct {
		name  string
		files map[string][]byte
		order []string
		want  error
	}{
		{"ok", map[string][]byte{"manifest.json": good, "popcan.db": sqliteHead}, []string{"popcan.db", "manifest.json"}, nil},
		{"traversal", map[string][]byte{"../x": {1}}, []string{"../x"}, ErrArchive},
		{"absolute", map[string][]byte{"/etc/x": {1}}, []string{"/etc/x"}, ErrArchive},
		{"unknown", map[string][]byte{"other": {1}}, []string{"other"}, ErrArchive},
		{"skills escape", map[string][]byte{"skills/../../x": {1}}, []string{"skills/../../x"}, ErrArchive},
		{"duplicate", map[string][]byte{"popcan.db": sqliteHead}, []string{"popcan.db", "popcan.db"}, ErrArchive},
		{"older", map[string][]byte{"manifest.json": older, "popcan.db": sqliteHead}, []string{"popcan.db", "manifest.json"}, ErrArchive},
		{"backup key", map[string][]byte{"backup-keys/current": {1}, "manifest.json": good}, []string{"backup-keys/current", "manifest.json"}, ErrArchive},
		{"newer", map[string][]byte{"later/x": {1}, "manifest.json": newer}, []string{"later/x", "manifest.json"}, ErrNewer},
		{"no manifest", map[string][]byte{"popcan.db": sqliteHead}, []string{"popcan.db"}, ErrArchive},
		{"not sqlite", map[string][]byte{"manifest.json": good, "popcan.db": []byte("nope, not sqlite at all")}, []string{"manifest.json", "popcan.db"}, ErrArchive},
		{"too many", map[string][]byte{"skills/a": {1}, "skills/b": {1}, "skills/c": {1}}, []string{"skills/a", "skills/b", "skills/c"}, ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Extract(bytes.NewReader(archive(t, tt.files, tt.order)), t.TempDir(), Limits{Entries: 2, Bytes: 1 << 20})
			if (tt.want == nil) != (err == nil) || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Fatalf("err %v want %v", err, tt.want)
			}
		})
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "skills/l", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	_ = tw.Close()
	_ = gz.Close()
	if _, err := Extract(&buf, t.TempDir(), DefaultLimits); !errors.Is(err, ErrArchive) {
		t.Fatal("symlink accepted")
	}
	if _, err := Extract(strings.NewReader("garbage"), t.TempDir(), DefaultLimits); !errors.Is(err, ErrArchive) {
		t.Fatal("garbage accepted")
	}
}

func FuzzExtract(f *testing.F) {
	good, _ := json.Marshal(Manifest{Format: Format, ID: "bk_x"})
	f.Add(archive(f, map[string][]byte{"manifest.json": good, "popcan.db": sqliteHead}, []string{"manifest.json", "popcan.db"}))
	f.Add([]byte("garbage"))
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := t.TempDir()
		_, _ = Extract(bytes.NewReader(b), dir, Limits{Entries: 20, Bytes: 1 << 16})
		_ = filepath.WalkDir(filepath.Dir(dir), func(p string, d os.DirEntry, err error) error {
			if err == nil && !strings.HasPrefix(p, filepath.Dir(dir)) {
				t.Fatalf("escaped to %s", p)
			}
			return nil
		})
	})
}

type signIns struct{ at time.Time }

func (s signIns) SignedInAt(context.Context, string) (time.Time, error) { return s.at, nil }

func TestAPI(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	data := t.TempDir()
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := New(e.Store.DB, e.Store.Q, data, "test", func() time.Time { return now })
	si := &signIns{at: now}
	Register(e.API, svc, si, Settings{
		Schedule: func(context.Context) string { return "0 18 * * *" },
		Keep:     func(context.Context) Keep { return Keep{3, 3} },
		Window:   func(context.Context) time.Duration { return 10 * time.Minute },
	})
	e.Start()
	e.Owner()
	code, body := e.Do(http.MethodPost, "/api/v1/backups", "")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var it BackupItem
	_ = json.Unmarshal([]byte(body), &it)
	if it.Status != "running" {
		t.Fatalf("a backup is made before the answer: %s", body)
	}
	svc.Wait()
	if c, b := e.Do(http.MethodGet, "/api/v1/backups-status", ""); c != 200 || !strings.Contains(b, `"count":1`) {
		t.Fatalf("status %d %s", c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/backups/"+it.ID+"/archive", ""); c != 200 || !strings.HasPrefix(b, cryptMagic) {
		t.Fatalf("download %d", c)
	}
	si.at = now.Add(-time.Hour)
	if c, _ := e.Do(http.MethodGet, "/api/v1/backups/"+it.ID+"/archive", ""); c != http.StatusPreconditionRequired {
		t.Fatalf("stale download %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", ""); c != http.StatusPreconditionRequired {
		t.Fatalf("stale restore %d", c)
	}
	si.at = now
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	owner := e.Token
	e.Token = tok
	for _, r := range [][2]string{{http.MethodGet, "/api/v1/backups/" + it.ID + "/archive"}, {http.MethodPost, "/api/v1/backups/" + it.ID + "/restore"}, {http.MethodDelete, "/api/v1/backups/" + it.ID}} {
		if c, _ := e.Do(r[0], r[1], ""); c != 403 {
			t.Fatalf("token %s %s: %d", r[0], r[1], c)
		}
	}
	e.Token = owner
	if c, b := e.Do(http.MethodPost, "/api/v1/backups/"+it.ID+"/restore", ""); c != 200 || !strings.Contains(b, `"progress":0`) {
		t.Fatalf("restore %d %s", c, b)
	}
	svc.Wait()
	if c, b := e.Do(http.MethodGet, "/api/v1/backups-status", ""); c != 200 || !strings.Contains(b, `"needsRestart":true`) || !strings.Contains(b, `"pendingRestore":"`+it.ID) || strings.Contains(b, `"restoring"`) {
		t.Fatalf("status after restore %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/backups-restore", ""); c != 204 && c != 200 {
		t.Fatalf("cancel %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/backups/"+it.ID, ""); c != 204 && c != 200 {
		t.Fatalf("delete %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/backups/bk_nope", ""); c != 404 {
		t.Fatalf("missing %d", c)
	}
}
