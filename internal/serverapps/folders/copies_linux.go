package folders

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
	"modernc.org/sqlite"
)

const (
	marks       = "marks.json"
	maxText     = 1 << 20
	maxLite     = 256
	liteHead    = "SQLite format 3\x00"
	liteWait    = "10000"
	besideParts = 1
)

type marked struct {
	App  uint64            `json:"app"`
	Left map[string]uint64 `json:"left,omitempty"`
}

func (t tree) copies(j Job, r *Result) error {
	for _, name := range []string{j.Fresh, j.Drop} {
		if name == "" {
			continue
		}
		// No app has a dot in its name, so this is never the folder of one.
		if p, err := parts(name); err != nil || len(p) != besideParts || !strings.Contains(name, ".") {
			return ErrJob
		}
		root, err := os.OpenRoot(t.apps)
		if err != nil {
			return err
		}
		err = root.RemoveAll(name)
		if err == nil && name == j.Fresh {
			err = root.Mkdir(name, 0o755)
		}
		_ = root.Close()
		if err != nil {
			return err
		}
	}
	if j.Besides != "" {
		if p, err := parts(j.Besides); err != nil || len(p) != besideParts {
			return ErrJob
		}
		root, err := os.OpenRoot(t.apps)
		if err != nil {
			return err
		}
		err = besides(root, j.Besides, j.Spare)
		_ = root.Close()
		if err != nil {
			return err
		}
	}
	if j.Put != nil {
		if err := t.write(j.Put.Path, strings.NewReader(j.Put.Text)); err != nil {
			return err
		}
	}
	if j.Fill != "" {
		if err := t.write(j.Fill, &chunks{in: os.Stdin}); err != nil {
			return err
		}
	}
	if j.Hand != nil {
		var err error
		if r.Text, err = t.hand(*j.Hand, &chunks{in: os.Stdin}); err != nil {
			return err
		}
	}
	if j.Handed != nil {
		var err error
		if r.In, err = t.handed(*j.Handed); err != nil {
			return err
		}
	}
	if j.Get != "" {
		b, err := t.read(j.Get)
		if err != nil {
			return err
		}
		r.Text = string(b)
	}
	for _, name := range j.Plain {
		if err := t.plain(name); err != nil {
			return err
		}
	}
	for _, name := range j.There {
		if p, err := parts(name); err != nil || len(p) == 0 {
			return ErrJob
		}
		switch n, err := t.number(name); {
		case errors.Is(err, ErrLink), errors.Is(err, unix.ENOTDIR):
		case err != nil:
			return err
		case n != 0:
			r.Names = append(r.Names, name)
		}
	}
	if j.Lite != nil {
		var err error
		if r.Lite, err = t.lite(*j.Lite); err != nil {
			return err
		}
	}
	if j.Place != nil {
		if err := t.place(*j.Place); err != nil {
			return err
		}
	}
	if j.Mark != nil {
		if err := t.mark(*j.Mark); err != nil {
			return err
		}
	}
	if j.Settle != nil {
		if err := t.settle(*j.Settle); err != nil {
			return err
		}
	}
	if j.Swap != nil {
		var err error
		r.In, err = t.swap(*j.Swap)
		return err
	}
	return nil
}

type chunks struct {
	in   io.Reader
	left uint32
	done bool
}

func (c *chunks) Read(b []byte) (int, error) {
	if c.done {
		return 0, io.EOF
	}
	if c.left == 0 {
		var head [4]byte
		if _, err := io.ReadFull(c.in, head[:]); err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		if c.left = binary.BigEndian.Uint32(head[:]); c.left == 0 {
			c.done = true
			return 0, io.EOF
		}
	}
	n, err := c.in.Read(b[:min(len(b), int(c.left))])
	c.left -= uint32(n)
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// at opens the folder a path lies in.
func (t tree) at(name string) (fd int, base string, err error) {
	if _, err := parts(name); err != nil || name == "." {
		return -1, "", ErrJob
	}
	fd, _, err = walk(t.apps, path.Dir(name), 0)
	return fd, path.Base(name), err
}

func (t tree) write(name string, from io.Reader) error {
	fd, base, err := t.at(name)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Unlinkat(fd, base, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	n, err := unix.Openat(fd, base, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(n), base)
	_, err = io.CopyBuffer(struct{ io.Writer }{f}, from, make([]byte, 1<<20))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = unix.Unlinkat(fd, base, 0)
	}
	return err
}

func (t tree) plain(name string) error {
	fd, base, err := t.at(name)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	n, err := below(fd, base, unix.O_PATH)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(n) }()
	var st unix.Stat_t
	if err := unix.Fstat(n, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return ErrLink
	}
	return nil
}

func (t tree) read(name string) ([]byte, error) {
	fd, base, err := t.at(name)
	if errors.Is(err, unix.ENOENT) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	n, err := below(fd, base, unix.O_RDONLY|unix.O_NONBLOCK)
	if errors.Is(err, unix.ENOENT) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(n), base)
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxText))
}

// lite opens the databases by their paths: whoever calls it mounts nothing but this app's folder, so that a link an app
// puts in the way leads to nobody else's data.
func (t tree) lite(l Lite) ([]LiteFile, error) {
	root, err := os.OpenRoot(t.apps)
	if err != nil {
		return nil, err
	}
	err = root.RemoveAll(l.Into)
	_ = root.Close()
	if err != nil {
		return nil, err
	}
	into, _, err := walk(t.apps, l.Into, 0o700)
	if err != nil {
		return nil, err
	}
	_ = unix.Close(into)
	var out []LiteFile
	seen := map[string]bool{}
	for _, folder := range l.Folders {
		top := path.Join(l.App, folder)
		fd, _, err := walk(t.apps, top, 0)
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		if err != nil {
			return nil, err
		}
		names, err := databases(fd, "")
		_ = unix.Close(fd)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			at := path.Join(folder, n)
			if seen[at] || Within(at, l.Skip) {
				continue
			}
			if seen[at] = true; len(out) == maxLite {
				return nil, ErrJob
			}
			x := LiteFile{Path: at, Copy: strconv.Itoa(len(out)) + ".sqlite"}
			if err := liteCopy(path.Join(t.apps, l.App, at), path.Join(t.apps, l.Into, x.Copy)); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
	}
	return out, nil
}

func databases(fd int, at string) ([]string, error) {
	names, err := list(fd, -1)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		sub, err := below(fd, n, unix.O_PATH)
		if errors.Is(err, unix.ENOENT) || errors.Is(err, ErrLink) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var st unix.Stat_t
		if err = unix.Fstat(sub, &st); err == nil {
			switch st.Mode & unix.S_IFMT {
			case unix.S_IFDIR:
				var more []string
				if strings.Count(at, "/") < maxDepth {
					more, err = databases(sub, path.Join(at, n))
				}
				out = append(out, more...)
			case unix.S_IFREG:
				if st.Size >= 512 && isLite(fd, n) {
					out = append(out, path.Join(at, n))
				}
			}
		}
		_ = unix.Close(sub)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isLite(fd int, name string) bool {
	n, err := below(fd, name, unix.O_RDONLY|unix.O_NONBLOCK)
	if err != nil {
		return false
	}
	defer func() { _ = unix.Close(n) }()
	b := make([]byte, len(liteHead))
	got, _ := unix.Read(n, b)
	return got == len(b) && string(b) == liteHead
}

func liteCopy(from, to string) error {
	u := url.URL{Scheme: "file", Path: from, RawQuery: "mode=rw&_pragma=busy_timeout(" + liteWait + ")"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	c, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Raw(func(d any) error {
		x, ok := d.(interface {
			NewBackup(to string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.ErrUnsupported
		}
		b, err := x.NewBackup(to)
		if err != nil {
			return err
		}
		_, err = b.Step(-1)
		return errors.Join(err, b.Finish())
	})
}

// place gives each copy the owner and the rights of the file it takes the place of. The app may have moved that file away
// before the rest was read: then the copy is its folder's.
func (t tree) place(p Placed) error {
	from, _, err := walk(t.apps, p.From, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(from) }()
	one := func(f LiteFile) error {
		if x, err := parts(f.Copy); err != nil || len(x) != 1 {
			return ErrJob
		}
		if _, err := parts(f.Path); err != nil {
			return err
		}
		fd, base, err := t.at(path.Join(p.App, f.Path))
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { _ = unix.Close(fd) }()
		var st unix.Stat_t
		err = unix.Fstatat(fd, base, &st, unix.AT_SYMLINK_NOFOLLOW)
		if errors.Is(err, unix.ENOENT) {
			err = unix.Fstat(fd, &st)
			st.Mode = 0o600
		}
		if err != nil {
			return err
		}
		n, err := below(from, f.Copy, unix.O_RDWR)
		if err != nil {
			return err
		}
		err = errors.Join(unix.Fchown(n, int(st.Uid), int(st.Gid)), unix.Fchmod(n, st.Mode&0o7777), unix.Fsync(n), unix.Close(n))
		if err != nil {
			return err
		}
		for _, end := range []string{"-wal", "-shm", "-journal"} {
			if err := unix.Unlinkat(fd, base+end, 0); err != nil && !errors.Is(err, unix.ENOENT) {
				return err
			}
		}
		return unix.Renameat(from, f.Copy, fd, base)
	}
	for _, f := range p.Files {
		if err := one(f); err != nil {
			return err
		}
	}
	return nil
}

func (t tree) number(name string) (uint64, error) {
	fd, _, err := walk(t.apps, name, 0)
	if errors.Is(err, unix.ENOENT) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = unix.Close(fd) }()
	var st unix.Stat_t
	err = unix.Fstat(fd, &st)
	return st.Ino, err
}

func (s Swap) fresh() string { return s.Beside + "/app" }

func (t tree) mark(s Swap) error {
	m := marked{Left: map[string]uint64{}}
	var err error
	if m.App, err = t.number(s.fresh()); err != nil || m.App == 0 {
		return errors.Join(err, ErrNone)
	}
	for _, name := range s.Left {
		if p, err := parts(name); err != nil || len(p) == 0 {
			return ErrJob
		}
		n, err := t.number(path.Join(s.fresh(), name))
		if err != nil {
			return err
		}
		if n != 0 {
			m.Left[name] = n
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	unix.Sync()
	return t.write(s.Beside+"/"+marks, strings.NewReader(string(b)))
}

func (t tree) exchange(a, b string) error {
	from, x, err := t.at(a)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(from) }()
	to, y, err := t.at(b)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(to) }()
	return errors.Join(unix.Renameat2(from, x, to, y, unix.RENAME_EXCHANGE), sync(from), sync(to))
}

func sync(fd int) error {
	d, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	return errors.Join(unix.Fsync(d), unix.Close(d))
}

// swap goes by the numbers of the new folders, so it can be cut anywhere and done again. It answers whether they are in
// place.
func (t tree) swap(s Swap) (bool, error) {
	b, err := t.read(s.Beside + "/" + marks)
	if err != nil {
		return false, err
	}
	var m marked
	if json.Unmarshal(b, &m) != nil || m.App == 0 {
		return false, ErrJob
	}
	now, err := t.number(s.App)
	if err != nil {
		return false, err
	}
	in := now == m.App
	if s.Look || !in && s.Back {
		return in, nil
	}
	if !in {
		fd, _, err := walk(t.apps, s.App, 0o755)
		if err != nil {
			return false, err
		}
		_ = unix.Close(fd)
		if err := t.exchange(s.App, s.fresh()); err != nil {
			return false, err
		}
	}
	for name, fresh := range m.Left {
		here, err := t.number(path.Join(s.App, name))
		if err != nil {
			return true, err
		}
		other, err := t.number(path.Join(s.fresh(), name))
		if err != nil {
			return true, err
		}
		if here == 0 || other == 0 || (here == fresh) == s.Back {
			continue
		}
		if err := t.exchange(path.Join(s.App, name), path.Join(s.fresh(), name)); err != nil {
			return true, err
		}
	}
	if s.Back {
		return false, t.exchange(s.App, s.fresh())
	}
	return true, nil
}

// settle can be cut anywhere and done again with the same files.
func (t tree) settle(s Settled) error {
	from, _, err := walk(t.apps, s.From, 0)
	if errors.Is(err, unix.ENOENT) {
		return ErrNone
	}
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(from) }()
	to, err := t.makeShared(s.Into)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(to) }()
	if err := merge(from, to, s.Over, 0); err != nil {
		return err
	}
	unix.Sync()
	return nil
}

func merge(from, to int, over bool, depth int) error {
	if depth > maxDepth {
		return ErrJob
	}
	names, err := list(from, -1)
	if err != nil {
		return err
	}
	for _, n := range names {
		err := put(from, to, n, n, over, depth)
		if errors.Is(err, errClash) {
			if err = put(from, to, n, n+Clash, over, depth); errors.Is(err, errClash) {
				err = ErrJob
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

var errClash = errors.New("a file and a folder have one name")

func put(from, to int, n, as string, over bool, depth int) error {
	err := unix.Renameat2(from, n, to, as, unix.RENAME_NOREPLACE)
	if !errors.Is(err, unix.EEXIST) {
		return err
	}
	var a, b unix.Stat_t
	if err := errors.Join(unix.Fstatat(from, n, &a, unix.AT_SYMLINK_NOFOLLOW), unix.Fstatat(to, as, &b, unix.AT_SYMLINK_NOFOLLOW)); err != nil {
		return err
	}
	here, there := a.Mode&unix.S_IFMT == unix.S_IFDIR, b.Mode&unix.S_IFMT == unix.S_IFDIR
	switch {
	case here && there:
		return mergeIn(from, to, n, as, over, depth)
	case !over:
		return nil
	case here != there:
		return errClash
	}
	return unix.Renameat(from, n, to, as)
}

func mergeIn(from, to int, name, as string, over bool, depth int) error {
	a, err := below(from, name, unix.O_PATH|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(a) }()
	b, err := below(to, as, unix.O_PATH|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(b) }()
	return merge(a, b, over, depth+1)
}
