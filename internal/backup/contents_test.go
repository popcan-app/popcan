package backup

import (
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
	"github.com/popcan-app/popcan/internal/store/db"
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
	t.Parallel()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	ctx := t.Context()
	own.SetSource(packed{t: t})
	it, err := own.CreateNow(ctx)
	if err != nil || strings.Join(it.Parts, ",") != "database,agent-data,storage,app-files" || len(it.Contents) != 2 || it.Contents[0].Bytes != 18 || it.Contents[1].Missing != MissingImage {
		t.Fatalf("%+v %v", it, err)
	}
	if left, _ := filepath.Glob(filepath.Join(data, "backups", "stage", "*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	put(t, filepath.Join(data, "agentdata/skill/shop/main.db"), "newer db")
	put(t, filepath.Join(data, "agentdata/skill/shop/main.db-wal"), "newer log")
	put(t, filepath.Join(data, "agentdata/skill/shop/main.db.restore"), "a migration that was taken back")
	put(t, filepath.Join(data, "agentdata/skill/shop/other.db"), "not in the backup")
	put(t, filepath.Join(data, "storage/shop/invoices/a.txt"), "newer file")
	if r, err := own.back(ctx, it.ID); err != nil || !r.NeedsRestart {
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
	if n := len(own.waitingApps()); n != 1 {
		t.Fatalf("%d apps wait", n)
	}
	if err := os.Remove(filepath.Join(data, waitingApps, "files/com.example.shop/data/files/notes.db-wal")); err != nil {
		t.Fatal(err)
	}
	if n := own.FilesWaiting(); n != 1 {
		t.Fatalf("%d files wait for the phone", n)
	}
	if left, err := own.RestoreApps(ctx, &appBack{err: ErrAppWaits}); left != 1 || !errors.Is(err, ErrAppWaits) {
		t.Fatalf("%d %v", left, err)
	}
	back := &appBack{got: map[string]string{}}
	if left, err := own.RestoreApps(ctx, back); left != 0 || err != nil || back.got["com.example.shop/data/files/notes.db"] != "app file" || len(back.from.Signers) != 1 {
		t.Fatalf("%d %v %+v", left, err, back)
	}
	if _, err := os.Stat(filepath.Join(data, waitingApps)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the copies stayed on the server")
	}
}

func TestAFailingSourceFailsTheBackup(t *testing.T) {
	t.Parallel()
	svc, _, data, _ := setup(t)
	own := popcanOf(t, svc)
	own.SetSource(packed{t: t, fail: errors.New("disk")})
	it, err := own.CreateNow(t.Context())
	if err != nil || it.Status != "failed" || it.Contents == nil {
		t.Fatalf("%+v %v", it, err)
	}
	if left, _ := filepath.Glob(filepath.Join(data, "backups", "stage", "*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestABackupThatWasErasedMeanwhileIsNoFailure(t *testing.T) {
	t.Parallel()
	svc, _, _, _ := setup(t)
	told := 0
	own := svc.Own(Options{Failed: func(context.Context, string, string) { told++ }})
	err := own.q.BackupSpotPut(t.Context(), db.BackupSpotPutParams{BackupID: "bk_gone", AreaID: "ar_gone", State: spotWaiting})
	if !erased(err) || erased(errors.New("disk")) || erased(nil) {
		t.Fatal(err)
	}
	own.failed(t.Context(), "bk_gone", triggerSchedule, err)
	if told != 0 {
		t.Error("the owner hears of a backup that is not there")
	}
	own.failed(t.Context(), "bk_gone", triggerSchedule, errors.New("disk"))
	if told != 1 {
		t.Error("another failure is not told")
	}
}

func TestOnlyKnownNamesComeOutOfABackup(t *testing.T) {
	t.Parallel()
	for name, ok := range map[string]bool{
		"agentdata/skill/shop/main.db": true, "storage/com-example-shop/a b/ü.txt": true, "appfiles/com.example.shop/user_de/shared_prefs/x.xml": true,
		"skills/shop/index.ts": true, "places.json": true, "stash.key": true, "assets/" + strings.Repeat("ab", 32): true,
		"storage/shop/.hidden": false, "storage/a.txt": false, "agentdata/skill/shop/main.db-wal": false, "agentdata/root/shop/main.db": false,
		"agentdata/skill/shop/x/main.db": false, "appfiles/com.example.shop/external/a": false, "appfiles/shop/data/a": false, "appfiles.json": false,
		"PENDING": false, "STARTED": false, "assets/x": false, "backup-keys/key.json": false, "other": false,
	} {
		dir := t.TempDir()
		m, _ := json.Marshal(Manifest{Format: Format, ID: "bk_x"})
		put(t, filepath.Join(dir, nameDB), "SQLite format 3\x00rest")
		put(t, filepath.Join(dir, nameManifest), string(m))
		put(t, filepath.Join(dir, name), "x")
		if _, err := checkTree(dir, DefaultLimits); (err == nil) != ok || err != nil && !errors.Is(err, ErrArchive) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhatIsNoBackupIsRefused(t *testing.T) {
	t.Parallel()
	const head = "SQLite format 3\x00rest"
	for name, c := range map[string]struct {
		change func(dir string) error
		want   error
	}{
		"whole":       {func(string) error { return nil }, nil},
		"no manifest": {func(dir string) error { return os.Remove(filepath.Join(dir, nameManifest)) }, ErrArchive},
		"no database": {func(dir string) error { return os.Remove(filepath.Join(dir, nameDB)) }, ErrArchive},
		"no SQLite":   {func(dir string) error { return os.WriteFile(filepath.Join(dir, nameDB), []byte("text"), 0o600) }, ErrArchive},
		"a link":      {func(dir string) error { return os.Symlink("/etc/passwd", filepath.Join(dir, nameKey)) }, ErrArchive},
		"newer": {func(dir string) error {
			return os.WriteFile(filepath.Join(dir, nameManifest), []byte(`{"format":4,"id":"bk_x"}`), 0o600)
		}, ErrNewer},
		"earlier": {func(dir string) error {
			return os.WriteFile(filepath.Join(dir, nameManifest), []byte(`{"format":2,"id":"bk_x"}`), 0o600)
		}, ErrArchive},
		"no words":  {func(dir string) error { return os.WriteFile(filepath.Join(dir, nameManifest), []byte("{"), 0o600) }, ErrArchive},
		"too large": {func(dir string) error { return os.WriteFile(filepath.Join(dir, nameKey), make([]byte, 1000), 0o600) }, ErrTooLarge},
	} {
		dir := t.TempDir()
		put(t, filepath.Join(dir, nameDB), head)
		put(t, filepath.Join(dir, nameManifest), `{"format":3,"id":"bk_x"}`)
		if err := c.change(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := checkTree(dir, Limits{Entries: 5, Bytes: 500}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func FuzzReadManifest(f *testing.F) {
	b, _ := json.Marshal(Manifest{Format: Format, ID: "bk_x", Parts: []string{"database"}, Contents: []BackupContent{{Kind: ContentStorage, Owner: "skill:shop", Path: "a"}}})
	f.Add(b)
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := readManifest(b)
		if err != nil {
			return
		}
		c := m.clean()
		if len(c.Parts) > len(manifestParts) || len(c.Contents) > maxContents {
			t.Fatal("over its limits")
		}
	})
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
	t.Parallel()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	ctx := t.Context()
	own.SetSource(clashing{packed{t: t}})
	it, err := own.CreateNow(ctx)
	if err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	put(t, filepath.Join(data, "storage/shop/a/new"), "a folder now")
	put(t, filepath.Join(data, "storage/shop/x"), "a file now")
	if _, err := own.back(ctx, it.ID); err != nil {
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
	t.Parallel()
	svc, st, data, _ := setup(t)
	own := popcanOf(t, svc)
	ctx := t.Context()
	own.SetSource(packed{t: t})
	it, err := own.CreateNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := own.back(ctx, it.ID); err != nil {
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
	t.Parallel()
	stop := errors.New("the power went")
	for at := 0; ; at++ {
		svc, st, data, _ := setup(t)
		own := popcanOf(t, svc)
		ctx := t.Context()
		own.SetSource(packed{t: t})
		put(t, filepath.Join(data, nameKey), "key in the backup")
		put(t, filepath.Join(data, dirSkills, "shop", "index.ts"), "skill in the backup")
		it, err := own.CreateNow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := own.back(ctx, it.ID); err != nil {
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
