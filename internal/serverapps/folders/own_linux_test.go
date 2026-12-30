package folders

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type ownText struct {
	text string
	run  bool
	fill int
}

func (t tree) sent(tb testing.TB, v Version, files map[string]ownText, order ...string) error {
	tb.Helper()
	var in bytes.Buffer
	var body strings.Builder
	for _, name := range order {
		f := files[name]
		v.Files = append(v.Files, OwnFile{Path: name, Sum: fmt.Sprintf("%x", sha256.Sum256([]byte(f.text))), Size: int64(len(f.text)), Run: f.run, Fill: f.fill})
		body.WriteString(f.text)
	}
	line, err := json.Marshal(v)
	if err != nil {
		tb.Fatal(err)
	}
	in.Write(append(line, '\n'))
	in.WriteString(body.String())
	return t.own(&in)
}

func reads(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAVersionOfOwnFilesIsWholeOrNotThere(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	at := filepath.Join(tr.top, "files/one")
	files := map[string]ownText{"a.conf": {text: "a"}, "bin/run.sh": {text: "#!/bin/sh\n", run: true}}
	for range 2 {
		if err := tr.sent(t, Version{App: "one", Name: "v1"}, files, "a.conf", "bin/run.sh"); err != nil {
			t.Fatal(err)
		}
	}
	for name, mode := range map[string]os.FileMode{"a.conf": 0o444, "bin/run.sh": 0o555} {
		if i, err := os.Lstat(filepath.Join(at, "v1", name)); err != nil || i.Mode() != mode {
			t.Error(name, i, err)
		}
	}
	for _, harm := range []func(dir string) error{
		func(dir string) error { return os.Remove(filepath.Join(dir, "a.conf")) },
		func(dir string) error {
			return errors.Join(os.Remove(filepath.Join(dir, "a.conf")), os.WriteFile(filepath.Join(dir, "a.conf"), []byte("b"), 0o444))
		},
		func(dir string) error {
			return errors.Join(os.Remove(filepath.Join(dir, "a.conf")), os.Symlink("/etc/passwd", filepath.Join(dir, "a.conf")))
		},
		func(dir string) error { return os.Chmod(filepath.Join(dir, "bin/run.sh"), 0o444) },
		func(dir string) error { return os.WriteFile(filepath.Join(dir, "more"), nil, 0o444) },
	} {
		if err := harm(filepath.Join(at, "v1")); err != nil {
			t.Fatal(err)
		}
		if err := tr.sent(t, Version{App: "one", Name: "v1"}, files, "a.conf", "bin/run.sh"); err != nil {
			t.Fatal(err)
		}
		list, _ := os.ReadDir(filepath.Join(at, "v1"))
		if got := reads(t, filepath.Join(at, "v1/a.conf")); got != "a" || len(list) != 2 {
			t.Error(got, list)
		}
	}
	files["a.conf"] = ownText{text: "c"}
	if err := tr.sent(t, Version{App: "one", Name: "v2", Keep: []string{"v1"}}, files, "a.conf"); err != nil {
		t.Fatal(err)
	}
	if reads(t, filepath.Join(at, "v1/a.conf")) != "a" || reads(t, filepath.Join(at, "v2/a.conf")) != "c" {
		t.Error("a new version touched the old one")
	}
	if err := tr.sent(t, Version{App: "one", Name: "v2"}, files, "a.conf"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(at, "v1")); !os.IsNotExist(err) {
		t.Error("an old version stayed")
	}
	if err := tr.sent(t, Version{App: "one"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(at); !os.IsNotExist(err) {
		t.Error("the folder of an app without files stayed")
	}
}

func TestAHostileVersionIsRefused(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	for _, name := range []string{"../x", "/x", "a/../../x", "a//b", "./a", "a\x00b"} {
		if err := tr.sent(t, Version{App: "one", Name: "v1"}, map[string]ownText{name: {text: "x"}}, name); !errors.Is(err, ErrJob) {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, v := range []Version{{App: "..", Name: "v1"}, {App: "one", Name: "../v"}, {App: "one", Name: ".new"}, {App: "a/b", Name: "v"}, {App: "one", Name: "v", Start: []OwnCopy{{From: "a", To: "../two"}}}} {
		if err := tr.sent(t, v, nil); !errors.Is(err, ErrJob) {
			t.Errorf("%+v: %v", v, err)
		}
	}
	line := fmt.Sprintf(`{"app":"one","name":"v1","files":[{"path":"a","sum":"%064d","size":1}]}`+"\nx", 0)
	if err := tr.own(strings.NewReader(line)); !errors.Is(err, ErrJob) {
		t.Error("a file that is not what its sum says:", err)
	}
	if err := os.Symlink(tr.apps, filepath.Join(tr.top, "files")); err != nil {
		t.Fatal(err)
	}
	if err := tr.sent(t, Version{App: "one", Name: "v1"}, nil); !errors.Is(err, ErrLink) {
		t.Error(err)
	}
}

func TestAFirstCopyIsMadeOnlyWhereNothingIs(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	app := filepath.Join(tr.apps, "one")
	for _, d := range []string{"config/sub", "empty", "full", "../two"} {
		if err := os.MkdirAll(filepath.Join(app, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		os.WriteFile(filepath.Join(app, "full/mine"), []byte("mine"), 0o600), os.Symlink("../two", filepath.Join(app, "link")),
		os.Symlink("nowhere", filepath.Join(app, "dangling")), os.MkdirAll(tr.filled, 0o755), os.WriteFile(filepath.Join(tr.filled, "1"), []byte("value"), 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]ownText{"conf/a": {text: "a"}, "conf/sub/b": {text: "$B", fill: 1}, "run.sh": {text: "#!", run: true}}
	v := Version{App: "one", Name: "v1", Start: []OwnCopy{
		{"conf", "config"}, {"conf", "full"}, {"conf/a", "empty"}, {"run.sh", "new/dir/run.sh"}, {"conf/a", "link/a"}, {"conf/a", "dangling"}, {"conf", "link"},
	}}
	send := func() {
		t.Helper()
		if err := tr.sent(t, v, files, "conf/a", "conf/sub/b", "run.sh"); err != nil {
			t.Fatal(err)
		}
	}
	send()
	for name, want := range map[string]string{"config/a": "a", "config/sub/b": "value", "empty": "a", "new/dir/run.sh": "#!", "full/mine": "mine"} {
		if got := reads(t, filepath.Join(app, name)); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if i, err := os.Stat(filepath.Join(app, "new/dir/run.sh")); err != nil || i.Mode() != 0o755 {
		t.Error(i, err)
	}
	for _, name := range []string{"one/full/a", "two/a", "one/nowhere", "one.starting"} {
		if _, err := os.Lstat(filepath.Join(tr.apps, name)); !os.IsNotExist(err) {
			t.Error("there is", name)
		}
	}
	if err := errors.Join(os.WriteFile(filepath.Join(app, "config/a"), []byte("changed"), 0o600), os.Remove(filepath.Join(app, "new/dir/run.sh"))); err != nil {
		t.Fatal(err)
	}
	send()
	if reads(t, filepath.Join(app, "config/a")) != "changed" || reads(t, filepath.Join(app, "new/dir/run.sh")) != "#!" {
		t.Error("a copy was written over, or did not come back")
	}
}
