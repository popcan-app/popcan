//go:build linux

package volcopy

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type inode struct{ dev, ino uint64 }

type dirMeta struct {
	path string
	st   *syscall.Stat_t
	mode fs.FileMode
}

func Copy(src, dst string, clean bool) (Stats, error) {
	var stats Stats
	src, dst = filepath.Clean(src), filepath.Clean(dst)
	if !filepath.IsAbs(src) || !filepath.IsAbs(dst) || src == dst || strings.HasPrefix(dst+"/", src+"/") || strings.HasPrefix(src+"/", dst+"/") {
		return stats, ErrPath
	}
	if fi, err := os.Lstat(src); err != nil || !fi.IsDir() {
		return stats, ErrPath
	}
	if fi, err := os.Lstat(dst); err != nil || !fi.IsDir() {
		return stats, ErrPath
	}
	if clean {
		entries, err := os.ReadDir(dst)
		if err != nil {
			return stats, err
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(dst, e.Name())); err != nil {
				return stats, err
			}
		}
	}
	links := map[inode]string{}
	var dirs []dirMeta
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return ErrUnsupported
		}
		mode := fi.Mode()
		switch {
		case mode.IsDir():
			if rel != "." {
				if err := os.Mkdir(out, 0o700); err != nil {
					return err
				}
			}
			dirs = append(dirs, dirMeta{path: out, st: st, mode: mode})
			stats.Dirs++
			stats.XattrErrors += copyXattrs(p, out)
			return nil
		case mode.IsRegular():
			key := inode{st.Dev, st.Ino}
			if st.Nlink > 1 {
				if first, ok := links[key]; ok {
					stats.Links++
					return os.Link(first, out)
				}
				links[key] = out
			}
			n, err := copyFile(p, out)
			if err != nil {
				return err
			}
			stats.Bytes += n
			stats.Files++
		case mode&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, out); err != nil {
				return err
			}
			stats.Symlinks++
		case mode&(fs.ModeNamedPipe|fs.ModeDevice|fs.ModeCharDevice) != 0:
			if err := unix.Mknod(out, st.Mode, int(st.Rdev)); err != nil {
				return err
			}
			stats.Special++
		default:
			stats.Skipped++
			return nil
		}
		if err := unix.Lchown(out, int(st.Uid), int(st.Gid)); err != nil {
			return err
		}
		if mode&fs.ModeSymlink == 0 {
			if err := unix.Chmod(out, st.Mode&0o7777); err != nil {
				return err
			}
		}
		stats.XattrErrors += copyXattrs(p, out)
		return setTimes(out, st)
	})
	if err != nil {
		return stats, err
	}
	for _, d := range slices.Backward(dirs) {
		if err := unix.Lchown(d.path, int(d.st.Uid), int(d.st.Gid)); err != nil {
			return stats, err
		}
		if err := unix.Chmod(d.path, d.st.Mode&0o7777); err != nil {
			return stats, err
		}
		if err := setTimes(d.path, d.st); err != nil {
			return stats, err
		}
	}
	return stats, flush(dst)
}

// flush brings the copy to the disk before anybody is told that it is whole.
func flush(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return unix.Syncfs(int(f.Fd()))
}

func copyFile(src, dst string) (int64, error) {
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

func setTimes(p string, st *syscall.Stat_t) error {
	ts := []unix.Timespec{unix.NsecToTimespec(st.Atim.Nano()), unix.NsecToTimespec(st.Mtim.Nano())}
	return unix.UtimesNanoAt(unix.AT_FDCWD, p, ts, unix.AT_SYMLINK_NOFOLLOW)
}

func copyXattrs(src, dst string) int {
	size, err := unix.Llistxattr(src, nil)
	if err != nil || size <= 0 {
		return 0
	}
	buf := make([]byte, min(size, 64<<10))
	size, err = unix.Llistxattr(src, buf)
	if err != nil {
		return 1
	}
	failed := 0
	for name := range strings.SplitSeq(string(buf[:size]), "\x00") {
		if name == "" {
			continue
		}
		val := make([]byte, 64<<10)
		n, err := unix.Lgetxattr(src, name, val)
		if err != nil {
			failed++
			continue
		}
		if err := unix.Lsetxattr(dst, name, val[:n], 0); err != nil && !errors.Is(err, unix.ENOTSUP) {
			failed++
		}
	}
	return failed
}
