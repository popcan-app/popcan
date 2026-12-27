package folders

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func ground(t *testing.T) tree {
	t.Helper()
	dir := t.TempDir()
	tr := tree{filepath.Join(dir, "data"), filepath.Join(dir, "shared"), filepath.Join(dir, "doors"), filepath.Join(dir, "images"), "/proc"}
	for _, d := range []string{tr.apps, tr.shared, tr.doors, filepath.Join(tr.images, "0/etc")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tr
}

func me() User { return User{Name: "0:0"} }

func TestALinkIsNeverFollowed(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	if os.Getuid() == 0 {
		if r := tr.run(Job{Make: []Folder{{Path: "two/data", Owner: me()}}}); r.Fault() != nil {
			t.Fatal(r)
		}
	} else if err := os.MkdirAll(filepath.Join(tr.apps, "two/data"), 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(tr.apps, "two/data/secret")
	if err := os.WriteFile(secret, make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tr.apps, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{filepath.Join(tr.apps, "one/data"), filepath.Join(tr.shared, "media"), filepath.Join(tr.doors, "one")} {
		if err := os.Symlink(filepath.Join(tr.apps, "two/data"), at); err != nil {
			t.Fatal(err)
		}
	}
	for name, j := range map[string]Job{
		"a folder": {Make: []Folder{{Path: "one/data", Owner: me()}}}, "below it": {Make: []Folder{{Path: "one/data/sub", Owner: me()}}},
		"a shared one": {Make: []Folder{{Shared: true, Path: "media"}}}, "its rules": {Share: []Share{{Path: "media", User: User{Name: "7"}}}},
		"a door": {Door: "one"},
	} {
		if r := tr.run(j); !errors.Is(r.Fault(), ErrLink) {
			t.Errorf("%s: %+v", name, r)
		}
	}
	r := tr.run(Job{Measure: true})
	if r.Fault() != nil || r.Apps["one"] >= 1<<20 || r.Apps["two"] < 1<<20 || len(r.Shared) != 0 {
		t.Errorf("%+v", r)
	}
	if r := tr.run(Job{Remove: "one"}); r.Fault() != nil {
		t.Fatal(r)
	}
	if _, err := os.Stat(secret); err != nil {
		t.Error("the other app's folder went too:", err)
	}
	if _, err := os.Lstat(filepath.Join(tr.apps, "one")); err == nil {
		t.Error("it stays")
	}
	for _, bad := range []string{"..", ".", "one/data", "/"} {
		if r := tr.run(Job{Remove: bad}); r.Fault() == nil {
			t.Errorf("removed %q", bad)
		}
	}
}

func TestASharedFolderLetsBothIn(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	media := filepath.Join(tr.shared, "media")
	if err := os.MkdirAll(filepath.Join(media, "films"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(media, "films/old")
	if err := os.WriteFile(old, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Setxattr(media, aclAccess, fromMode(0o755).with(1000, 7).bytes(), 0); errors.Is(err, unix.ENOTSUP) {
		t.Skip("this file system has no rules")
	}
	for range 2 {
		r := tr.run(Job{Share: []Share{{Path: "media", User: User{Name: "1000"}, Write: true}, {Path: "media", User: User{Name: "33"}}}})
		if r.Fault() != nil {
			t.Fatal(r)
		}
	}
	fresh := filepath.Join(media, "films/new")
	if err := os.WriteFile(fresh, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string][2]uint16{media: {7, 5}, filepath.Join(media, "films"): {7, 5}, old: {6, 4}, fresh: {6, 4}} {
		a, err := getACL(at, aclAccess, 0)
		if err != nil || !a.lets(1000, want[0]) || !a.lets(33, want[1]) || a.lets(33, 2) {
			t.Errorf("%s: %v %v", at, a, err)
		}
	}
}

func TestErasingLeavesOnlyWhatIsOutside(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	outside := filepath.Join(t.TempDir(), "kept")
	for _, dir := range []string{filepath.Join(tr.apps, "one/data"), filepath.Join(tr.shared, "media"), outside} {
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "x"), nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(tr.shared, "link")); err != nil {
		t.Fatal(err)
	}
	if r := tr.run(Job{Erase: true}); r.Fault() != nil {
		t.Fatal(r)
	}
	for _, dir := range []string{tr.apps, tr.shared} {
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
			t.Error(dir, left, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "x")); err != nil {
		t.Error("a link was followed", err)
	}
}

func TestACopyFromElsewhereStaysInItsApp(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	put := func(name, text string) {
		t.Helper()
		at := filepath.Join(tr.apps, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	text := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(tr.apps, name))
		return string(b)
	}
	put("one.j/app/data/x", "new")
	put("one.j/copy/0.sqlite", "bad")
	put("two/data/db", "theirs")
	put("one/data/x", "old")
	for name, j := range map[string]Job{
		"a file":   {Place: &Placed{App: "one.j/app", From: "one.j/copy", Files: []LiteFile{{Path: "../../two/data/db", Copy: "0.sqlite"}}}},
		"a source": {Place: &Placed{App: "one.j/app", From: "one.j/copy/../../two", Files: []LiteFile{{Path: "data/x", Copy: "db"}}}},
		"a folder": {Mark: &Swap{App: "one", Beside: "one.j", Left: []string{"../two"}}},
		"itself":   {Mark: &Swap{App: "one", Beside: "one.j", Left: []string{"."}}},
	} {
		if r := tr.run(j); !errors.Is(r.Fault(), ErrJob) {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if err := os.Symlink("../../two/data/db", filepath.Join(tr.apps, "one.j/copy/db.dump")); err != nil {
		t.Fatal(err)
	}
	if r := tr.run(Job{Plain: []string{"one.j/copy/db.dump"}}); !errors.Is(r.Fault(), ErrLink) {
		t.Errorf("a dump that is a link: %+v", r)
	}
	if r := tr.run(Job{Plain: []string{"one.j/copy/0.sqlite"}}); r.Fault() != nil {
		t.Error(r)
	}
	if text("two/data/db") != "theirs" {
		t.Error("the other app's file changed")
	}
	// The app had moved the file away when the rest was read.
	r := tr.run(Job{Place: &Placed{App: "one.j/app", From: "one.j/copy", Files: []LiteFile{{Path: "data/gone.db", Copy: "0.sqlite"}, {Path: "no/such.db", Copy: "1.sqlite"}}}})
	if r.Fault() != nil || text("one.j/app/data/gone.db") != "bad" {
		t.Errorf("%+v %q", r, text("one.j/app/data/gone.db"))
	}
	put("one-more/x", "stays")
	if r := tr.run(Job{Remove: "one"}); r.Fault() != nil || text("one.j/app/data/x") != "" || text("one-more/x") != "stays" {
		t.Errorf("%+v", r)
	}
}

func TestACopySettlesAmongWhatIsThere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		into string
		over bool
		want map[string]string
	}{
		"fill":   {".", false, map[string]string{"same": "now", "sub/both": "now", "sub/new": "then", "gone": "then", "kind/x": "now", "own": "now"}},
		"over":   {".", true, map[string]string{"same": "then", "sub/both": "then", "sub/new": "then", "gone": "then", "kind/x": "now", "kind.restored": "then", "own": "now"}},
		"beside": {"Restored 1", false, map[string]string{"same": "now", "Restored 1/same": "then", "Restored 1/sub/new": "then", "Restored 1/kind": "then", "sub/both": "now"}},
	} {
		tr := ground(t)
		put := func(at, text string) {
			t.Helper()
			if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(text), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		job := Job{Settle: &Settled{From: "files-main-.job/files", Into: c.into, Over: c.over}}
		if r := tr.run(job); !errors.Is(r.Fault(), ErrNone) {
			t.Fatal(name, r)
		}
		for range 2 {
			for _, f := range []string{"same", "sub/both", "sub/new", "gone", "kind"} {
				put(filepath.Join(tr.apps, job.Settle.From, f), "then")
			}
			for _, f := range []string{"same", "sub/both", "kind/x", "own"} {
				put(filepath.Join(tr.shared, f), "now")
			}
			if r := tr.run(job); r.Fault() != nil {
				t.Fatal(name, r)
			}
			for f, want := range c.want {
				if b, err := os.ReadFile(filepath.Join(tr.shared, f)); err != nil || string(b) != want {
					t.Errorf("%s: %s is %q %v", name, f, b, err)
				}
			}
		}
	}
	tr := ground(t)
	if err := errors.Join(os.MkdirAll(filepath.Join(tr.apps, "a.b/files/media"), 0o755), os.WriteFile(filepath.Join(tr.apps, "a.b/files/media/x"), nil, 0o600), os.Symlink(tr.apps, filepath.Join(tr.shared, "media"))); err != nil {
		t.Fatal(err)
	}
	if r := tr.run(Job{Settle: &Settled{From: "a.b/files", Into: ".", Over: true}}); r.Fault() != nil {
		t.Fatal(r)
	}
	if _, err := os.Stat(filepath.Join(tr.apps, "x")); err == nil {
		t.Error("a link was followed")
	}
	if _, err := os.Stat(filepath.Join(tr.shared, "media"+Clash, "x")); err != nil {
		t.Error("the folder of the copy is lost without a word:", err)
	}
}
