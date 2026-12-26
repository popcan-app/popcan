package carry

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"hash/fnv"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxDepth = 900
	maxValue = 64 << 10
	// settled is how old a change must be before the kernel has surely written the pages of a mapped file and will date
	// the next change anew.
	settled = 10 * time.Minute
)

type inode struct{ dev, ino uint64 }

// found is one name in a folder that is open, so nothing on the way to it can be swapped for a link.
type found struct {
	path   string
	parent int
	base   string
	st     unix.Stat_t
}

func (f found) kind() uint32 { return f.st.Mode & unix.S_IFMT }

func (f found) inode() inode { return inode{f.st.Dev, f.st.Ino} }

func (f found) linked() bool { return f.st.Nlink > 1 && f.kind() != unix.S_IFDIR }

// walk visits the folder and all below it, each folder's names in order. A name that is gone meanwhile is left out.
func walk(ctx context.Context, dir string, visit func(found) error) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	top := found{path: ".", parent: fd, base: "."}
	if err := unix.Fstat(fd, &top.st); err != nil {
		_ = unix.Close(fd)
		return err
	}
	if err := visit(top); err != nil {
		_ = unix.Close(fd)
		return err
	}
	return descend(ctx, fd, "", 0, visit)
}

func gone(err error) bool {
	return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ESTALE)
}

func descend(ctx context.Context, fd int, path string, depth int, visit func(found) error) error {
	d := os.NewFile(uintptr(fd), ".")
	defer d.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > maxDepth {
		return ErrFailed
	}
	names, err := d.Readdirnames(-1)
	if err != nil && !gone(err) {
		return err
	}
	slices.Sort(names)
	for _, n := range names {
		f := found{path: path + n, parent: fd, base: n}
		if err := unix.Fstatat(fd, n, &f.st, unix.AT_SYMLINK_NOFOLLOW); gone(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := visit(f); err != nil {
			return err
		}
		if f.kind() != unix.S_IFDIR {
			continue
		}
		sub, err := unix.Openat(fd, n, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if gone(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := descend(ctx, sub, f.path+"/", depth+1, visit); err != nil {
			return err
		}
	}
	return nil
}

func size(ctx context.Context, dir string) (Size, error) {
	s := Size{Now: time.Now().Unix()}
	seen := map[inode]bool{}
	err := walk(ctx, dir, func(f found) error {
		s.Files++
		if f.linked() {
			if seen[f.inode()] {
				return nil
			}
			seen[f.inode()] = true
		}
		s.Disk += f.st.Blocks * 512
		return nil
	})
	if err != nil {
		return Size{}, err
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err != nil {
		return Size{}, err
	}
	s.Free, s.Inodes = int64(fs.Bavail)*fs.Bsize, int64(fs.Ffree)
	if fs.Files == 0 {
		s.Inodes = 0
	}
	return s, nil
}

// unlink leaves one name of every file that has more. Files are written in place, and names that are no longer one file
// at the other side would go on overwriting each other here. The rounds after it link again what belongs together.
func unlink(ctx context.Context, dir string) error {
	seen := map[inode]bool{}
	return walk(ctx, dir, func(f found) error {
		if !f.linked() {
			return nil
		}
		if !seen[f.inode()] {
			seen[f.inode()] = true
			return nil
		}
		return unix.Unlinkat(f.parent, f.base, 0)
	})
}

// names writes what a round is about, each name with a zero behind it. All names of one file are in the same part, so
// that they stay one file.
func names(ctx context.Context, dir string, a ask, to io.Writer) error {
	w := bufio.NewWriter(to)
	since := time.Unix(a.Since, 0).Add(-settled).Unix()
	if a.Since > time.Now().Unix() {
		// The clock was set back, so the times of what changed meanwhile say nothing.
		since = 0
	}
	err := walk(ctx, dir, func(f found) error {
		switch a.Kind {
		case fresh, over:
			if f.kind() != unix.S_IFREG || f.st.Ctim.Sec < since {
				return nil
			}
		default:
			h := fnv.New64a()
			if f.linked() {
				_ = binary.Write(h, binary.LittleEndian, []uint64{f.st.Dev, f.st.Ino})
			} else {
				_, _ = io.WriteString(h, f.path)
			}
			if f.path == "." || h.Sum64()%uint64(a.Of) != uint64(a.Part) {
				return nil
			}
		}
		_, err := w.WriteString("./" + f.path + "\x00")
		return err
	})
	return errors.Join(err, w.Flush())
}

// flush brings what was copied to the disk before anybody is told that it is whole.
func flush(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return unix.Syncfs(int(f.Fd()))
}

func short(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)[:16]) }

func digest(s string) string {
	h := sha256.New()
	_, _ = io.WriteString(h, s)
	return short(h)
}

// attrs is a digest of the extended attributes with the ACLs.
func (f found) attrs() (string, error) {
	at := "/proc/self/fd/" + strconv.Itoa(f.parent) + "/" + f.base
	b := make([]byte, maxValue)
	n, err := unix.Llistxattr(at, b)
	if errors.Is(err, unix.ENOTSUP) || err == nil && n == 0 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	all := strings.Split(strings.TrimSuffix(string(b[:n]), "\x00"), "\x00")
	slices.Sort(all)
	h, some := sha256.New(), false
	for _, name := range all {
		if name == "security.selinux" {
			continue
		}
		n, err := unix.Lgetxattr(at, name, b)
		if err != nil {
			return "", err
		}
		some = true
		_ = binary.Write(h, binary.LittleEndian, []uint32{uint32(len(name)), uint32(n)})
		_, _ = io.WriteString(h, name)
		_, _ = h.Write(b[:n])
	}
	if !some {
		return "", nil
	}
	return short(h), nil
}

func (f found) target() (string, error) {
	b := make([]byte, 8<<10)
	n, err := unix.Readlinkat(f.parent, f.base, b)
	if err != nil {
		return "", err
	}
	return digest(string(b[:n])), nil
}

func (f found) contents(ctx context.Context, buf []byte) (string, error) {
	fd, err := unix.Openat(f.parent, f.base, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	in := os.NewFile(uintptr(fd), f.base)
	defer in.Close()
	h := sha256.New()
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := in.Read(buf)
		_, _ = h.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			return short(h), nil
		}
		if err != nil {
			return "", err
		}
	}
}

// each makes the entry of every name in the order of a list. Without devices it counts them instead.
func each(ctx context.Context, dir string, contents inFiles, devices bool, visit func(entry) error) (leftOut int64, err error) {
	first := map[inode]string{}
	var buf []byte
	if contents != nil {
		buf = make([]byte, 1<<20)
	}
	err = walk(ctx, dir, func(f found) error {
		k := f.kind()
		if !devices && (k == unix.S_IFBLK || k == unix.S_IFCHR) {
			leftOut++
			return nil
		}
		e := entry{Name: []byte(f.path), Mode: f.st.Mode, UID: f.st.Uid, GID: f.st.Gid, Sec: f.st.Mtim.Sec, Nsec: f.st.Mtim.Nsec}
		var err error
		if e.Attrs, err = f.attrs(); err != nil {
			return err
		}
		if f.linked() {
			if at, ok := first[f.inode()]; ok {
				e.Link = digest(at)
			} else {
				first[f.inode()] = f.path
			}
		}
		switch k {
		case unix.S_IFLNK:
			e.Text, err = f.target()
		case unix.S_IFREG:
			e.Size = f.st.Size
			if contents != nil && e.Link == "" && contents(f.path) {
				e.Text, err = f.contents(ctx, buf)
			}
		}
		if err != nil {
			return err
		}
		return visit(e)
	})
	return leftOut, err
}
