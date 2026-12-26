package folders

import (
	"errors"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// inside opens a place of an image, whose links lead no further than its root. fd is -1 when nothing is there.
func (t tree) inside(p Place) (fd int, st unix.Stat_t, err error) {
	if x, err := parts(p.In); err != nil || len(x) != 1 {
		return -1, st, ErrJob
	}
	root, err := unix.Open(path.Join(t.images, p.In), unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, st, err
	}
	defer func() { _ = unix.Close(root) }()
	fd, err = unix.Openat2(root, p.Path, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_MAGICLINKS})
	if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP) {
		return -1, st, nil
	}
	if err == nil {
		err = unix.Fstat(fd, &st)
	}
	return fd, st, err
}

func isDir(st unix.Stat_t) bool { return st.Mode&unix.S_IFMT == unix.S_IFDIR }

func (t tree) look(l Look, r *Result) error {
	for _, p := range l.Places {
		fd, st, err := t.inside(p)
		if err != nil {
			return err
		}
		if fd >= 0 {
			_ = unix.Close(fd)
			if !isDir(st) {
				r.Other = append(r.Other, p)
			}
		}
	}
	if l.Dir == "" {
		return nil
	}
	fd, _, err := walk(t.apps, l.Dir, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	tops, err := list(fd, -1)
	for _, top := range tops {
		sub, bad := below(fd, top, unix.O_PATH|unix.O_DIRECTORY)
		if bad != nil {
			continue
		}
		names, bad := list(sub, -1)
		_ = unix.Close(sub)
		err = errors.Join(err, bad)
		for _, n := range names {
			r.Names = append(r.Names, top+"/"+n)
		}
	}
	return err
}

func (t tree) seed(s Seed) (bool, error) {
	to, err := parts(s.To)
	if err != nil || len(to) < 2 {
		return false, ErrJob
	}
	fd, _, err := walk(t.apps, s.To, 0)
	if err != nil {
		return false, err
	}
	names, err := list(fd, 1)
	_ = unix.Close(fd)
	if err != nil || len(names) > 0 {
		return false, err
	}
	from, st, err := t.inside(s.From)
	if err != nil || from < 0 {
		return false, err
	}
	defer func() { _ = unix.Close(from) }()
	if !isDir(st) {
		return false, nil
	}
	root, err := os.OpenRoot(t.apps)
	if err != nil {
		return false, err
	}
	defer root.Close()
	// No app has a dot in its name.
	beside := to[0] + ".seed"
	if err := root.RemoveAll(beside); err != nil {
		return false, err
	}
	base, _, err := walk(t.apps, ".", 0)
	if err != nil {
		return false, err
	}
	defer func() { _ = unix.Close(base) }()
	c := copier{top: base, links: map[[2]uint64]string{}}
	err = c.one(from, st, base, beside, beside, 0)
	if err == nil {
		err = flush(base)
	}
	if err == nil {
		var into int
		if into, _, err = walk(t.apps, path.Dir(s.To), 0); err == nil {
			err = unix.Renameat(base, beside, into, path.Base(s.To))
			_ = unix.Close(into)
		}
	}
	return err == nil, errors.Join(err, root.RemoveAll(beside))
}

func flush(at int) error {
	fd, err := unix.Openat(at, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	return unix.Syncfs(fd)
}

// copier copies what nobody changes meanwhile: an image, or a volume of an app that stands still.
type copier struct {
	top int
	// links are the files with more than one name, by where the first one went.
	links map[[2]uint64]string
}

func (c copier) one(from int, st unix.Stat_t, dir int, name, at string, depth int) error {
	if depth > maxDepth {
		return ErrJob
	}
	mode := st.Mode & 0o7777
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		if err := unix.Mkdirat(dir, name, 0o700); err != nil {
			return err
		}
		to, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		defer func() { _ = unix.Close(to) }()
		if err := c.all(from, to, at, depth); err != nil {
			return err
		}
		return dress(from, to, st, mode)
	case unix.S_IFREG:
		id := [2]uint64{uint64(st.Dev), st.Ino} //nolint:unconvert // Dev has another type elsewhere
		if first, ok := c.links[id]; ok && st.Nlink > 1 {
			return unix.Linkat(c.top, first, dir, name, 0)
		}
		to, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err != nil {
			return err
		}
		out := os.NewFile(uintptr(to), name)
		defer out.Close()
		in, err := os.Open("/proc/self/fd/" + strconv.Itoa(from))
		if err != nil {
			return err
		}
		defer in.Close()
		if _, err := io.Copy(out, in); err != nil {
			return err
		}
		if st.Nlink > 1 {
			c.links[id] = at
		}
		return dress(from, to, st, mode)
	case unix.S_IFLNK:
		b := make([]byte, unix.PathMax)
		n, err := unix.Readlinkat(from, "", b)
		if err != nil {
			return err
		}
		if err := unix.Symlinkat(string(b[:n]), dir, name); err != nil {
			return err
		}
		return unix.Fchownat(dir, name, int(st.Uid), int(st.Gid), unix.AT_SYMLINK_NOFOLLOW)
	case unix.S_IFIFO:
		if err := unix.Mkfifoat(dir, name, 0o600); err != nil {
			return err
		}
		return errors.Join(unix.Fchownat(dir, name, int(st.Uid), int(st.Gid), unix.AT_SYMLINK_NOFOLLOW), unix.Fchmodat(dir, name, mode, 0))
	}
	return nil
}

func (c copier) all(from, to int, at string, depth int) error {
	names, err := list(from, -1)
	if err != nil {
		return err
	}
	for _, n := range names {
		fd, err := unix.Openat(from, n, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		var st unix.Stat_t
		if err = unix.Fstat(fd, &st); err == nil {
			err = c.one(fd, st, to, n, at+"/"+n, depth+1)
		}
		_ = unix.Close(fd)
		if err != nil {
			return err
		}
	}
	return nil
}

// dress gives a copy the owner, the rights, the marks and the time of what it was made from.
func dress(from, to int, st unix.Stat_t, mode uint32) error {
	if err := unix.Fchown(to, int(st.Uid), int(st.Gid)); err != nil {
		return err
	}
	if err := unix.Fchmod(to, mode); err != nil {
		return err
	}
	source := "/proc/self/fd/" + strconv.Itoa(from)
	b := make([]byte, 64<<10)
	if n, err := unix.Listxattr(source, b); err == nil {
		for name := range strings.SplitSeq(string(b[:n]), "\x00") {
			if !strings.HasPrefix(name, "user.") && !strings.HasPrefix(name, "system.posix_acl_") && name != "security.capability" {
				continue
			}
			v := make([]byte, 64<<10)
			n, err := unix.Getxattr(source, name, v)
			if err == nil {
				err = unix.Fsetxattr(to, name, v[:n], 0)
			}
			if err != nil {
				return err
			}
		}
	}
	return unix.UtimesNanoAt(unix.AT_FDCWD, "/proc/self/fd/"+strconv.Itoa(to), []unix.Timespec{st.Atim, st.Mtim}, 0)
}
