package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
)

type packed struct {
	t    *testing.T
	fail error
}

func (p packed) file(text string) *os.File {
	p.t.Helper()
	f, err := os.CreateTemp(p.t.TempDir(), "")
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { _ = f.Close() })
	if _, err := f.WriteString(text); err != nil {
		p.t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		p.t.Fatal(err)
	}
	return f
}

func (p packed) Collect(_ context.Context, k Pack) error {
	if p.fail != nil {
		return p.fail
	}
	if st, err := os.Stat(k.Dir()); err != nil || !st.IsDir() {
		p.t.Errorf("no folder to work in: %v", err)
	}
	for _, err := range []error{
		k.Database(agentdata.Owner{Kind: "skill", ID: "shop"}, "main", p.file("db in the backup")),
		k.Storage("shop", "invoices/a.txt", p.file("file in the backup")),
		k.Storage("shop", "invoices/a.txt", p.file("the same again")),
		k.App("com.example.shop", "data/files/notes.db", p.file("app file")),
	} {
		if err != nil {
			return err
		}
	}
	for _, bad := range []error{k.Storage("shop", "../x", p.file("")), k.Storage("../shop", "x", p.file("")), k.App("com.example.shop", "data/../../x", p.file("")), k.Database(agentdata.Owner{Kind: "other", ID: "x"}, "main", p.file(""))} {
		if !errors.Is(bad, ErrInvalid) {
			p.t.Errorf("a bad name went in: %v", bad)
		}
	}
	k.Signed(BackupApp{Package: "com.example.shop", Signers: []string{strings.Repeat("a", 64)}})
	k.List(BackupContent{Kind: ContentStorage, Owner: "skill:shop", Path: "invoices/**", Files: 1, Bytes: 18})
	k.List(BackupContent{Kind: ContentBrowser, Owner: "skill:shop", Path: "main", Missing: MissingImage})
	return nil
}

type appBack struct {
	err  error
	got  map[string]string
	from BackupApp
}

func (a *appBack) RestoreApp(_ context.Context, app BackupApp, root *os.Root, files []string) error {
	if a.err != nil {
		return a.err
	}
	a.from = app
	for _, f := range files {
		b, err := root.ReadFile(f)
		if err != nil {
			return err
		}
		a.got[app.Package+"/"+f] = string(b)
	}
	return nil
}

func put(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func text(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "missing"
	}
	return string(b)
}

func TestDeclaredContentsComeBack(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		svc, st, data, _ := setup(t)
		ctx := t.Context()
		svc.SetSource(packed{t: t})
		req := RestoreRequest{}
		if encrypted {
			k, err := svc.CreateKey(ctx)
			if err != nil {
				t.Fatal(err)
			}
			req.RecoveryKey = k.RecoveryKey
		}
		it, err := svc.Create(ctx, "manual")
		if err != nil || strings.Join(it.Parts, ",") != "database,agent-data,storage,app-files" || len(it.Contents) != 2 || it.Contents[0].Bytes != 18 || it.Contents[1].Missing != MissingImage {
			t.Fatalf("%+v %v", it, err)
		}
		if left, _ := filepath.Glob(filepath.Join(data, "backups", "*")); len(left) != 1 {
			t.Fatalf("left behind: %v", left)
		}
		put(t, filepath.Join(data, "agentdata/skill/shop/main.db"), "newer db")
		put(t, filepath.Join(data, "agentdata/skill/shop/main.db-wal"), "newer log")
		put(t, filepath.Join(data, "agentdata/skill/shop/main.db.restore"), "a migration that was taken back")
		put(t, filepath.Join(data, "agentdata/skill/shop/other.db"), "not in the backup")
		put(t, filepath.Join(data, "storage/shop/invoices/a.txt"), "newer file")
		if r, err := svc.Restore(ctx, it.ID, req); err != nil || !r.NeedsRestart {
			t.Fatalf("%+v %v", r, err)
		}
		_ = st.Close()
		if _, err := ApplyPending(data); err != nil {
			t.Fatal(err)
		}
		for p, want := range map[string]string{
			"agentdata/skill/shop/main.db":                      "db in the backup",
			"agentdata/skill/shop/main.db-wal":                  "missing",
			"agentdata/skill/shop/main.db.restore":              "missing",
			"agentdata/skill/shop/other.db":                     "not in the backup",
			"storage/shop/invoices/a.txt":                       "file in the backup",
			"restore.previous/agentdata/skill/shop/main.db":     "newer db",
			"restore.previous/agentdata/skill/shop/main.db-wal": "newer log",
			"restore.previous/storage/shop/invoices/a.txt":      "newer file",
		} {
			if got := text(filepath.Join(data, p)); got != want {
				t.Errorf("%s: %q", p, got)
			}
		}
		put(t, filepath.Join(data, waitingApps, "files/com.example.shop/data/files/notes.db-wal"), "log")
		if n := svc.Status(ctx, "", 1).AppFiles; n != 1 {
			t.Fatalf("the panel says %d apps wait", n)
		}
		if err := os.Remove(filepath.Join(data, waitingApps, "files/com.example.shop/data/files/notes.db-wal")); err != nil {
			t.Fatal(err)
		}
		if n := svc.FilesWaiting(); n != 1 {
			t.Fatalf("%d files wait for the phone", n)
		}
		if left, err := svc.RestoreApps(ctx, &appBack{err: ErrAppWaits}); left != 1 || !errors.Is(err, ErrAppWaits) {
			t.Fatalf("%d %v", left, err)
		}
		back := &appBack{got: map[string]string{}}
		if left, err := svc.RestoreApps(ctx, back); left != 0 || err != nil || back.got["com.example.shop/data/files/notes.db"] != "app file" || len(back.from.Signers) != 1 {
			t.Fatalf("%d %v %+v", left, err, back)
		}
		if _, err := os.Stat(filepath.Join(data, waitingApps)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("the copies stayed on the server")
		}
	}
}

func TestAFailingSourceFailsTheBackup(t *testing.T) {
	svc, _, data, _ := setup(t)
	svc.SetSource(packed{t: t, fail: errors.New("disk")})
	it, err := svc.Create(t.Context(), "manual")
	if err != nil || it.Status != "failed" || it.Contents == nil {
		t.Fatalf("%+v %v", it, err)
	}
	if left, _ := filepath.Glob(filepath.Join(data, "backups", "*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestAFormatOneBackupStillRestores(t *testing.T) {
	svc, st, data, _ := setup(t)
	ctx := t.Context()
	it, err := svc.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := json.Marshal(map[string]any{"format": 1, "id": it.ID, "created": 1, "version": "old", "parts": []string{"database", "skills"}, "devices": []any{}})
	old := map[string][]byte{"popcan.db": sqliteHead, "skills/apps/a/index.ts": []byte("old code"), "manifest.json": m}
	if err := os.WriteFile(svc.file(it.ID), archive(t, old, []string{"popcan.db", "skills/apps/a/index.ts", "manifest.json"}), 0o600); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(data, "storage/shop/a.txt"), "stays")
	if _, err := svc.Restore(ctx, it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if id, err := ApplyPending(data); err != nil || id != it.ID {
		t.Fatal(id, err)
	}
	if text(filepath.Join(data, "skills/apps/a/index.ts")) != "old code" || text(filepath.Join(data, "storage/shop/a.txt")) != "stays" {
		t.Fatal("the old backup was not put back as it was")
	}
}

func TestDeclaredNamesAreChecked(t *testing.T) {
	one, _ := json.Marshal(Manifest{Format: 1, ID: "bk_x"})
	two, _ := json.Marshal(Manifest{Format: 2, ID: "bk_x"})
	three, _ := json.Marshal(Manifest{Format: 3, ID: "bk_x"})
	for _, tc := range []struct {
		name     string
		manifest []byte
		ok       bool
	}{
		{"agentdata/skill/shop/main.db", two, true},
		{"storage/com-example-shop/a b/ü.txt", two, true},
		{"appfiles/com.example.shop/user_de/shared_prefs/x.xml", two, true},
		{"storage/shop/a.txt", one, false},
		{"storage/shop/a.txt", three, false},
		{"storage/shop/.hidden", two, false},
		{"storage/shop//a.txt", two, false},
		{"storage/shop/b/../a.txt", two, false},
		{"storage/../appfiles.json", two, false},
		{"storage/a.txt", two, false},
		{"agentdata/skill/shop/main.db-wal", two, false},
		{"agentdata/root/shop/main.db", two, false},
		{"agentdata/skill/shop/x/main.db", two, false},
		{"appfiles/com.example.shop/external/a", two, false},
		{"appfiles/shop/data/a", two, false},
		{"appfiles.json", two, false},
		{"PENDING", two, false},
	} {
		files := map[string][]byte{"popcan.db": sqliteHead, tc.name: []byte("x"), "manifest.json": tc.manifest}
		_, err := Extract(bytes.NewReader(archive(t, files, []string{"popcan.db", tc.name, "manifest.json"})), t.TempDir(), DefaultLimits)
		if (err == nil) != tc.ok || err != nil && !errors.Is(err, ErrArchive) && !errors.Is(err, ErrNewer) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func FuzzDeclaredName(f *testing.F) {
	for _, s := range []string{"agentdata/skill/shop/main.db", "storage/shop/a/b.txt", "appfiles/com.example.shop/data/files/a", "storage/shop/../x", "skills/../storage"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, ok := cleanName(s)
		if !ok {
			return
		}
		if !filepath.IsLocal(filepath.FromSlash(c)) || slices.Contains(strings.Split(c, "/"), "..") {
			t.Fatalf("%q became %q", s, c)
		}
		if declaredName(c) && c != s {
			t.Fatalf("%q was taken as %q", s, c)
		}
	})
}

type clashing struct{ packed }

func (c clashing) Collect(_ context.Context, k Pack) error {
	return errors.Join(
		k.Storage("shop", "a", c.file("file")), k.Storage("shop", "a/b", c.file("under it")),
		k.Storage("shop", "x/y", c.file("deep")), k.Storage("shop", "x", c.file("over it")),
	)
}

func TestNamesThatClashDoNotSpoilABackup(t *testing.T) {
	svc, st, data, _ := setup(t)
	ctx := t.Context()
	svc.SetSource(clashing{packed{t: t}})
	it, err := svc.Create(ctx, "manual")
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	put(t, filepath.Join(data, "storage/shop/a/new"), "a folder now")
	put(t, filepath.Join(data, "storage/shop/x"), "a file now")
	if _, err := svc.Restore(ctx, it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if _, err := ApplyPending(data); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		"storage/shop/a": "file", "storage/shop/x/y": "deep",
		"restore.previous/storage/shop/a/new": "a folder now", "restore.previous/storage/shop/x": "a file now",
	} {
		if got := text(filepath.Join(data, p)); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
}

func TestARestoreThatFailsCanBeTriedAgain(t *testing.T) {
	svc, st, data, _ := setup(t)
	ctx := t.Context()
	svc.SetSource(packed{t: t})
	it, err := svc.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(ctx, it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	put(t, filepath.Join(data, "agentdata/skill/shop/main.db"), "newer db")
	if err := os.Symlink(t.TempDir(), filepath.Join(data, "storage")); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPending(data); err == nil {
		t.Fatal("restored through a link")
	}
	if err := os.Remove(filepath.Join(data, "storage")); err != nil {
		t.Fatal(err)
	}
	if id, err := ApplyPending(data); err != nil || id != it.ID {
		t.Fatalf("the server does not start any more: %q %v", id, err)
	}
	for p, want := range map[string]string{"storage/shop/invoices/a.txt": "file in the backup", "agentdata/skill/shop/main.db": "db in the backup", "restore.previous/agentdata/skill/shop/main.db": "newer db", "restore.apps/files/com.example.shop/data/files/notes.db": "app file"} {
		if got := text(filepath.Join(data, p)); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
}

func TestARestoreThatStopsAnywhereGoesOn(t *testing.T) {
	stop := errors.New("the power went")
	for at := 0; ; at++ {
		svc, st, data, _ := setup(t)
		ctx := t.Context()
		svc.SetSource(packed{t: t})
		put(t, filepath.Join(data, nameKey), "key in the backup")
		put(t, filepath.Join(data, dirSkills, "shop", "index.ts"), "skill in the backup")
		it, err := svc.Create(ctx, "manual")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Restore(ctx, it.ID, RestoreRequest{}); err != nil {
			t.Fatal(err)
		}
		_ = st.Close()
		put(t, filepath.Join(data, nameKey), "newer key")
		put(t, filepath.Join(data, dirSkills, "shop", "index.ts"), "newer skill")
		put(t, filepath.Join(data, nameDB), "newer database")
		put(t, filepath.Join(data, nameDB+"-wal"), "newer log")
		put(t, filepath.Join(data, "agentdata/skill/shop/main.db"), "newer db")
		n := 0
		_, err = applyPending(data, func(from, to string) error {
			if n++; n > at {
				return stop
			}
			return os.Rename(from, to)
		})
		if err != nil && !errors.Is(err, stop) {
			t.Fatal(err)
		}
		done := err == nil
		if id, err := ApplyPending(data); err != nil || !done && id != it.ID {
			t.Fatalf("stopped after %d moves: the server does not start any more: %q %v", at, id, err)
		}
		for p, want := range map[string]string{
			nameKey: "key in the backup", dirSkills + "/shop/index.ts": "skill in the backup", "agentdata/skill/shop/main.db": "db in the backup", nameDB + "-wal": "missing",
			"restore.previous/" + nameKey: "newer key", "restore.previous/" + dirSkills + "/shop/index.ts": "newer skill", "restore.previous/" + nameDB: "newer database", "restore.previous/" + nameDB + "-wal": "newer log",
			"restore.previous/agentdata/skill/shop/main.db": "newer db", "restore/" + pendingFile: "missing",
		} {
			if got := text(filepath.Join(data, p)); got != want {
				t.Errorf("stopped after %d moves: %s: %q", at, p, got)
			}
		}
		if got := text(filepath.Join(data, nameDB)); !strings.HasPrefix(got, "SQLite format 3") {
			t.Errorf("stopped after %d moves: no database", at)
		}
		if done {
			if at < 7 {
				t.Fatalf("only %d moves were stopped", at)
			}
			return
		}
	}
}
