package handover

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// The account of what was flushed, by inode: the bytes of a file, or the names in a folder. A number that one test gave
// back is soon another's, so each folder of a test has an account of its own.
var flushed = struct {
	sync.Mutex
	files map[node][]byte
	names map[node]map[string]node
}{files: map[node][]byte{}, names: map[node]map[string]node{}}

type node struct {
	folder string
	inode  uint64
}

func init() {
	flush = func(f *os.File) error {
		if err := f.Sync(); err != nil {
			return err
		}
		return account(f.Name())
	}
}

func nodeOf(at string, i fs.FileInfo) node {
	name, _ := filepath.Rel(os.TempDir(), at)
	parts := strings.SplitN(name, string(filepath.Separator), 3)
	return node{filepath.Join(parts[:min(2, len(parts))]...), i.Sys().(*syscall.Stat_t).Ino}
}

func account(name string) error {
	i, err := os.Stat(name)
	if err != nil {
		return err
	}
	if !i.IsDir() {
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		flushed.Lock()
		defer flushed.Unlock()
		flushed.files[nodeOf(name, i)] = b
		delete(flushed.names, nodeOf(name, i))
		return nil
	}
	list, err := os.ReadDir(name)
	if err != nil {
		return err
	}
	names := map[string]node{}
	for _, e := range list {
		x, err := e.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		names[e.Name()] = nodeOf(name, x)
	}
	flushed.Lock()
	defer flushed.Unlock()
	flushed.names[nodeOf(name, i)] = names
	return nil
}

// kept takes all of a folder as flushed.
func kept(t testing.TB, dir string) {
	t.Helper()
	if err := filepath.WalkDir(dir, func(at string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return account(at)
	}); err != nil {
		t.Error(err)
	}
}

type loss string

const (
	nothing loss = "nothing is lost"
	// Everything that was not flushed is as before.
	names loss = "names and bytes are lost"
	// The names came to the disk by themselves, and the bytes behind them did not.
	bytes loss = "only bytes are lost"
)

// forget makes a data folder what a power cut leaves of it. The database of a main server flushes for itself.
func forget(t testing.TB, data string, how loss, server bool) {
	t.Helper()
	defer kept(t, data)
	if how == nothing {
		return
	}
	// internal/machines/role flushes its file with the folder around it.
	if i, err := os.Stat(filepath.Join(data, "machine")); err == nil {
		live, _ := os.ReadFile(filepath.Join(data, "machine", "role.json"))
		flushed.Lock()
		ino, there := flushed.names[nodeOf(data, i)]["role.json"]
		was := flushed.files[ino]
		flushed.Unlock()
		if there != (live != nil) || string(was) != string(live) {
			if live != nil {
				must(t, account(filepath.Join(data, "machine", "role.json")))
			}
			must(t, account(filepath.Join(data, "machine")))
		}
	}
	left := t.TempDir()
	mine := func(name string) bool { return name == "host" || server && strings.HasPrefix(name, database) }
	if how == bytes {
		must(t, filepath.WalkDir(data, func(at string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name, _ := filepath.Rel(data, at)
			i, err := d.Info()
			if err != nil || mine(topOf(name)) {
				return err
			}
			flushed.Lock()
			b := flushed.files[nodeOf(at, i)]
			flushed.Unlock()
			return os.WriteFile(at, b, 0o600)
		}))
		return
	}
	root, err := os.Stat(data)
	must(t, err)
	flushed.Lock()
	var build func(ino node, to string, top bool)
	build = func(ino node, to string, top bool) {
		for name, x := range flushed.names[ino] {
			if top && mine(name) {
				continue
			}
			if _, dir := flushed.names[x]; dir {
				must(t, os.Mkdir(filepath.Join(to, name), 0o700))
				build(x, filepath.Join(to, name), false)
				continue
			}
			must(t, os.WriteFile(filepath.Join(to, name), flushed.files[x], 0o600))
		}
	}
	build(nodeOf(data, root), left, true)
	flushed.Unlock()
	list, err := os.ReadDir(data)
	must(t, err)
	for _, e := range list {
		if !mine(e.Name()) {
			must(t, os.RemoveAll(filepath.Join(data, e.Name())))
		}
	}
	list, err = os.ReadDir(left)
	must(t, err)
	for _, e := range list {
		must(t, os.Rename(filepath.Join(left, e.Name()), filepath.Join(data, e.Name())))
	}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Error(err)
	}
}

func TestTheDiskForgets(t *testing.T) {
	t.Parallel()
	write := func(dir string) {
		must(t, put(filepath.Join(dir, "whole"), []byte("whole")))
		must(t, os.WriteFile(filepath.Join(dir, "never"), []byte("x"), 0o600))
		must(t, os.Rename(filepath.Join(dir, "old"), filepath.Join(dir, "new")))
	}
	for how, want := range map[loss][]string{nothing: {"never=x", "new=old", "whole=whole"}, names: {"old=old", "whole=whole"}, bytes: {"never=", "new=old", "whole=whole"}} {
		dir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, "old"), []byte("old"), 0o600))
		kept(t, dir)
		write(dir)
		forget(t, dir, how, false)
		var got []string
		list, err := os.ReadDir(dir)
		must(t, err)
		for _, e := range list {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			must(t, err)
			got = append(got, e.Name()+"="+string(b))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", how, got, want)
		}
	}
}
