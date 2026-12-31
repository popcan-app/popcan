package folders

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

func ground(t *testing.T) tree {
	t.Helper()
	dir := t.TempDir()
	tr := tree{filepath.Join(dir, "data"), filepath.Join(dir, "shared"), filepath.Join(dir, "doors"), filepath.Join(dir, "images"), "/proc", uint32(os.Getuid()), dir, filepath.Join(dir, "filled")}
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

func TestAFolderBelowIsAsOpenAsTheSharedOne(t *testing.T) {
	t.Parallel()
	root := os.Getuid() == 0
	all := Share{Path: ".", User: User{Name: "1000"}, Write: true}
	music := Job{Make: []Folder{{Shared: true, Path: "Media/Music"}}, Share: []Share{{Path: "Media/Music", User: User{Name: "33"}}}}
	begin := func(t *testing.T) tree {
		tr := ground(t)
		if err := unix.Setxattr(tr.shared, aclAccess, fromMode(0o755).with(1000, 7).bytes(), 0); errors.Is(err, unix.ENOTSUP) {
			t.Skip("this file system has no rules")
		}
		if root {
			if err := os.Chown(tr.shared, 70, 71); err != nil {
				t.Fatal(err)
			}
		}
		return tr
	}
	open := func(t *testing.T, at string, owned bool) {
		t.Helper()
		var st unix.Stat_t
		a, err := getACL(at, aclAccess, 0)
		if err = errors.Join(err, unix.Stat(at, &st)); err != nil || !a.lets(1000, 7) || !a.letsAll(7) || st.Mode&0o777 != 0o777 {
			t.Errorf("%s is closed: %o %v %v", at, st.Mode, a, err)
		}
		if root && owned && (st.Uid != 70 || st.Gid != 71) {
			t.Errorf("%s belongs to %d:%d", at, st.Uid, st.Gid)
		}
	}
	run := func(t *testing.T, tr tree, jobs ...Job) {
		t.Helper()
		for _, j := range jobs {
			if r := tr.run(j); r.Fault() != nil {
				t.Fatal(r)
			}
		}
	}
	t.Run("whoever comes first", func(t *testing.T) {
		for name, jobs := range map[string][]Job{"files": {{Share: []Share{all}}, music}, "music": {music, {Share: []Share{all}}}} {
			tr := begin(t)
			run(t, tr, jobs...)
			for _, at := range []string{"Media", "Media/Music"} {
				open(t, filepath.Join(tr.shared, at), name == "files")
			}
		}
	})
	t.Run("one that was made before", func(t *testing.T) {
		tr := begin(t)
		run(t, tr, Job{Share: []Share{all}})
		for _, at := range []string{"Media", "Media/Music"} {
			if err := os.Mkdir(filepath.Join(tr.shared, at), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		run(t, tr, Job{Share: music.Share}, music)
		for _, at := range []string{"Media", "Media/Music"} {
			open(t, filepath.Join(tr.shared, at), true)
		}
	})
	t.Run("not what the owner changed", func(t *testing.T) {
		tr := begin(t)
		run(t, tr, Job{Share: []Share{all}}, music)
		media, own, theirs := filepath.Join(tr.shared, "Media"), filepath.Join(tr.shared, "Own"), filepath.Join(tr.shared, "Theirs")
		if err := errors.Join(os.Chmod(media, 0o755), os.Mkdir(own, 0o755), os.Chmod(own, 0o750), os.Mkdir(theirs, 0o755)); err != nil {
			t.Fatal(err)
		}
		if root {
			if err := os.Chown(theirs, 5, 5); err != nil {
				t.Fatal(err)
			}
		} else {
			theirs = own
		}
		run(t, tr, music, Job{Make: []Folder{{Shared: true, Path: "Own"}, {Shared: true, Path: "Theirs"}}})
		for at, want := range map[string]os.FileMode{media: 0o755, theirs: 0o755, own: 0o750} {
			if st, err := os.Stat(at); err != nil || st.Mode().Perm() != want {
				t.Errorf("%s: %v %v", at, st.Mode(), err)
			}
		}
	})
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

func TestWhichFoldersAreThere(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	if err := errors.Join(os.MkdirAll(filepath.Join(tr.apps, "one/data/deep"), 0o755), os.WriteFile(filepath.Join(tr.apps, "one/file"), nil, 0o600), os.Symlink("data", filepath.Join(tr.apps, "one/link"))); err != nil {
		t.Fatal(err)
	}
	r := tr.run(Job{There: []string{"one/data", "one/never", "one/link", "one/link/deep", "one/file/x", "one/data/deep", "two/data"}})
	if r.Fault() != nil || !slices.Equal(r.Names, []string{"one/data", "one/data/deep"}) {
		t.Errorf("%+v", r)
	}
	for _, bad := range []string{"", ".", "../one", "/etc", "one/../two"} {
		if r := tr.run(Job{There: []string{bad}}); !errors.Is(r.Fault(), ErrJob) {
			t.Errorf("%q: %+v", bad, r)
		}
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
	put("bucket-one-files-/x", "stays")
	put("bucket-one-files-.j/app/x", "goes")
	put("bucket-one-files-.k/app/x", "goes")
	put("bucket-one-files-2-.j/app/x", "stays")
	for _, bad := range []string{".", "..", "one/x"} {
		if r := tr.run(Job{Besides: bad}); !errors.Is(r.Fault(), ErrJob) {
			t.Errorf("%q: %+v", bad, r)
		}
	}
	put("bucket-one-files-.copy/x", "read")
	put("bucket-one-files-.i/app/x", "goes")
	if r := tr.run(Job{Besides: "bucket-one-files-", Spare: "bucket-one-files-.copy"}); r.Fault() != nil || text("bucket-one-files-.copy/x") != "read" || text("bucket-one-files-.i/app/x") != "" {
		t.Errorf("%+v", r)
	}
	put("bucket-one-files-.j/app/x", "goes")
	if r := tr.run(Job{Besides: "bucket-one-files-"}); text("bucket-one-files-.copy/x") != "" || r.Fault() != nil || text("bucket-one-files-/x") != "stays" || text("bucket-one-files-2-.j/app/x") != "stays" || text("bucket-one-files-.j/app/x")+text("bucket-one-files-.k/app/x") != "" {
		t.Errorf("%+v", r)
	}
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
