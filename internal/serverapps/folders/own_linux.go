package folders

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	ownDir     = "files"
	maxVersion = 1 << 20
	maxFilled  = 512 << 10
	// starting is what a copy is called until it is whole. No app has a dot in its name.
	starting = ".starting"
)

func (v Version) ok() bool {
	one := func(name string) bool {
		p, err := parts(name)
		return err == nil && len(p) == 1 && !strings.HasPrefix(name, ".")
	}
	if !one(v.App) || v.Name != "" && !one(v.Name) || v.Name == "" && len(v.Files)+len(v.Start) > 0 {
		return false
	}
	for _, f := range v.Files {
		if p, err := parts(f.Path); err != nil || len(p) == 0 || f.Size < 0 || f.Fill < 0 {
			return false
		}
	}
	return !slices.ContainsFunc(v.Start, func(c OwnCopy) bool {
		_, from := parts(c.From)
		_, to := parts(c.To)
		return from != nil || to != nil
	})
}

func (t tree) own(in io.Reader) error {
	b := bufio.NewReader(in)
	err := t.ownFrom(b)
	if err != nil {
		// Whoever writes is heard to the end, so that it reads the fault and not a broken pipe.
		_, _ = io.Copy(io.Discard, b)
	}
	return err
}

func (t tree) ownFrom(b *bufio.Reader) error {
	line, err := b.ReadBytes('\n')
	if err != nil || len(line) > maxVersion {
		return ErrJob
	}
	var v Version
	if json.Unmarshal(line, &v) != nil || !v.ok() {
		return ErrJob
	}
	data := map[string][]byte{}
	for _, f := range v.Files {
		body, err := io.ReadAll(io.LimitReader(b, f.Size))
		sum := sha256.Sum256(body)
		if err != nil || hex.EncodeToString(sum[:]) != f.Sum {
			return ErrJob
		}
		data[f.Path] = body
	}
	if fd, _, err := walk(t.top, ownDir+"/"+v.App, 0o755); err != nil {
		return err
	} else if err := unix.Close(fd); err != nil {
		return err
	}
	root, err := os.OpenRoot(path.Join(t.top, ownDir, v.App))
	if err != nil {
		return err
	}
	defer root.Close()
	if v.Name != "" && !t.whole(root, v) {
		if err := t.writeVersion(root, v, data); err != nil {
			return err
		}
	}
	for _, c := range v.Start {
		if err := t.startCopy(v, c, data); err != nil {
			return err
		}
	}
	list, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	left := 0
	for _, e := range list {
		if e.Name() == v.Name || slices.Contains(v.Keep, e.Name()) {
			left++
			continue
		}
		if err := root.RemoveAll(e.Name()); err != nil {
			return err
		}
	}
	if left == 0 {
		return os.Remove(path.Join(t.top, ownDir, v.App))
	}
	return nil
}

func (f OwnFile) mode() fs.FileMode {
	if f.Run {
		return 0o555
	}
	return 0o444
}

// whole says that a version is here as it was written: each file with its bytes and its mark, and nothing beside them.
func (t tree) whole(root *os.Root, v Version) bool {
	want := map[string]OwnFile{}
	for _, f := range v.Files {
		want[f.Path] = f
	}
	seen := 0
	err := fs.WalkDir(root.FS(), v.Name, func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		i, err := e.Info()
		if err != nil {
			return err
		}
		st, ok := i.Sys().(*syscall.Stat_t)
		if e.IsDir() && i.Mode().Perm() == 0o755 {
			return nil
		}
		f, known := want[strings.TrimPrefix(name, v.Name+"/")]
		if !known || !i.Mode().IsRegular() || i.Mode() != f.mode() || i.Size() != f.Size || ok && st.Uid != t.root {
			return ErrOther
		}
		b, err := root.ReadFile(name)
		sum := sha256.Sum256(b)
		if err != nil || hex.EncodeToString(sum[:]) != f.Sum {
			return ErrOther
		}
		seen++
		return nil
	})
	return err == nil && seen == len(want)
}

func (t tree) writeVersion(root *os.Root, v Version, data map[string][]byte) error {
	const fresh = ".new"
	if err := root.RemoveAll(fresh); err != nil {
		return err
	}
	if err := root.Mkdir(fresh, 0o755); err != nil {
		return err
	}
	for _, f := range v.Files {
		if err := putFile(root, fresh+"/"+f.Path, data[f.Path], f.mode()); err != nil {
			return err
		}
	}
	if err := syncAt(root); err != nil {
		return err
	}
	if err := root.RemoveAll(v.Name); err != nil {
		return err
	}
	return root.Rename(fresh, v.Name)
}

func putFile(root *os.Root, name string, b []byte, mode fs.FileMode) error {
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Chmod(mode), f.Close())
}

func syncAt(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return unix.Syncfs(int(d.Fd()))
}

// startCopy gives an app its own copy of a file or folder while nothing is there. A link on the way or at the place
// itself is something the app made, so it is left alone.
func (t tree) startCopy(v Version, c OwnCopy, data map[string][]byte) error {
	place := v.App
	if c.To != "." {
		place += "/" + c.To
	}
	dir, base := path.Split(place)
	if dir == "" {
		dir = "."
	}
	// The folder it goes into is made by hand: what is new gets the owner of the one it lies in.
	parent, err := t.lead(path.Clean(dir))
	if errors.Is(err, ErrLink) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(parent) }()
	var st unix.Stat_t
	err = unix.Fstatat(parent, base, &st, unix.AT_SYMLINK_NOFOLLOW)
	there := err == nil
	if err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	if there {
		if !isDir(st) {
			return nil
		}
		fd, err := below(parent, base, unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			return err
		}
		skip := ""
		if c.To == "." {
			skip = spec.KeptDir
		}
		bare, err := hollow(fd, skip, 0)
		_ = unix.Close(fd)
		if err != nil || !bare {
			return err
		}
	} else if err := unix.Fstat(parent, &st); err != nil {
		return err
	}
	root, err := os.OpenRoot(t.apps)
	if err != nil {
		return err
	}
	defer root.Close()
	beside := v.App + starting
	if err := root.RemoveAll(beside); err != nil {
		return err
	}
	defer func() { _ = root.RemoveAll(beside) }()
	if err := root.Mkdir(beside, 0o755); err != nil {
		return err
	}
	if err := t.stage(root, beside+"/x", v, c.From, data, st); err != nil {
		return err
	}
	if err := syncAt(root); err != nil {
		return err
	}
	from, _, err := walk(t.apps, beside, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(from) }()
	return settleIn(from, "x", parent, base)
}

// lead opens a folder below those of the apps and makes what is missing of it, each with the owner of the one above.
func (t tree) lead(name string) (int, error) {
	names, err := parts(name)
	if err != nil {
		return -1, err
	}
	fd, _, err := walk(t.apps, ".", 0)
	if err != nil {
		return -1, err
	}
	for _, n := range names {
		var up unix.Stat_t
		err := unix.Mkdirat(fd, n, 0o755)
		made := err == nil
		next := -1
		if made || errors.Is(err, unix.EEXIST) {
			next, err = below(fd, n, unix.O_PATH|unix.O_DIRECTORY)
		}
		if err == nil && made {
			if err = unix.Fstat(fd, &up); err == nil {
				err = unix.Fchownat(next, "", int(up.Uid), int(up.Gid), unix.AT_EMPTY_PATH)
			}
			if err != nil {
				_ = unix.Close(next)
			}
		}
		_ = unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
	}
	return fd, nil
}

// hollow says that a folder holds nothing but folders, whatever is in the one called skip.
func hollow(fd int, skip string, depth int) (bool, error) {
	if depth > maxDepth {
		return false, nil
	}
	names, err := list(fd, -1)
	if err != nil {
		return false, err
	}
	for _, n := range names {
		if n == skip {
			continue
		}
		sub, err := below(fd, n, unix.O_PATH|unix.O_DIRECTORY)
		if errors.Is(err, ErrLink) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		bare, err := hollow(sub, "", depth+1)
		_ = unix.Close(sub)
		if err != nil || !bare {
			return false, err
		}
	}
	return true, nil
}

// stage writes the copy beside the app, with the owner of the place it goes to.
func (t tree) stage(root *os.Root, at string, v Version, from string, data map[string][]byte, owner unix.Stat_t) error {
	for _, f := range v.Files {
		rest, ok := f.Path, from == "."
		if !ok {
			if rest, ok = strings.CutPrefix(f.Path, from); !ok || rest != "" && rest[0] != '/' {
				continue
			}
			rest = strings.TrimPrefix(rest, "/")
		}
		b := data[f.Path]
		if f.Fill > 0 {
			var err error
			if b, err = readFilled(path.Join(t.filled, strconv.Itoa(f.Fill))); err != nil {
				return err
			}
		}
		mode := fs.FileMode(0o644)
		if f.Run {
			mode = 0o755
		}
		if err := putFile(root, path.Join(at, rest), b, mode); err != nil {
			return err
		}
	}
	return fs.WalkDir(root.FS(), at, func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return root.Lchown(name, int(owner.Uid), int(owner.Gid))
	})
}

func readFilled(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b bytes.Buffer
	_, err = io.Copy(&b, io.LimitReader(f, maxFilled))
	return b.Bytes(), err
}

// settleIn gives the copy its name at once when nothing is there, and puts it into the empty folders that are.
func settleIn(from int, name string, to int, base string) error {
	err := unix.Renameat2(from, name, to, base, unix.RENAME_NOREPLACE)
	if !errors.Is(err, unix.EEXIST) {
		return err
	}
	a, err := below(from, name, unix.O_PATH|unix.O_DIRECTORY)
	if errors.Is(err, ErrLink) {
		if err := unix.Unlinkat(to, base, unix.AT_REMOVEDIR); err != nil {
			return err
		}
		return unix.Renameat2(from, name, to, base, unix.RENAME_NOREPLACE)
	}
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(a) }()
	b, err := below(to, base, unix.O_PATH|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(b) }()
	names, err := list(a, -1)
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := settleIn(a, n, b, n); err != nil {
			return err
		}
	}
	return nil
}
