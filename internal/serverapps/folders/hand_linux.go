package folders

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	handLeft = time.Hour
	handLook = 300 * time.Millisecond
)

// hand gives the file the owner of the folder: the app made it, or it was made for the app.
func (t tree) hand(h Handed, from io.Reader) (string, error) {
	if h.Folder == "." || h.Name != HandName(h.Name) {
		return "", ErrJob
	}
	fd, _, err := walk(t.apps, h.Folder, 0)
	if errors.Is(err, unix.ENOENT) {
		return "", ErrNone
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := handSweep(fd); err != nil {
		return "", err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return "", err
	}
	hidden := HandedPrefix + rand.Text() + ".part"
	n, err := unix.Openat(fd, hidden, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(n), hidden)
	_, err = io.CopyBuffer(struct{ io.Writer }{f}, from, make([]byte, 1<<20))
	if err == nil {
		err = errors.Join(unix.Fchown(n, int(st.Uid), int(st.Gid)), unix.Fchmod(n, 0o664), f.Sync())
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = unix.Unlinkat(fd, hidden, 0)
		return "", err
	}
	for i := range maxHandTries {
		name := handTry(h.Name, i)
		err = unix.Renameat2(fd, hidden, fd, name, unix.RENAME_NOREPLACE)
		if err == nil {
			return name, sync(fd)
		}
		if !errors.Is(err, unix.EEXIST) {
			break
		}
	}
	_ = unix.Unlinkat(fd, hidden, 0)
	return "", err
}

// handSweep removes what a hand over that was cut left there.
func handSweep(fd int) error {
	names, err := list(fd, -1)
	if err != nil {
		return err
	}
	for _, n := range names {
		var st unix.Stat_t
		if !strings.HasPrefix(n, HandedPrefix) || unix.Fstatat(fd, n, &st, unix.AT_SYMLINK_NOFOLLOW) != nil ||
			st.Mode&unix.S_IFMT != unix.S_IFREG || time.Since(time.Unix(st.Mtim.Unix())) < handLeft {
			continue
		}
		if err := unix.Unlinkat(fd, n, 0); err != nil && !errors.Is(err, unix.ENOENT) {
			return err
		}
	}
	return nil
}

func (t tree) handed(h Handed) (bool, error) {
	if x, err := parts(h.Name); err != nil || len(x) != 1 || h.Folder == "." {
		return false, ErrJob
	}
	fd, _, err := walk(t.apps, h.Folder, 0)
	if err != nil {
		return false, err
	}
	defer func() { _ = unix.Close(fd) }()
	for end := time.Now().Add(h.Wait); ; time.Sleep(handLook) {
		var st unix.Stat_t
		err := unix.Fstatat(fd, h.Name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if errors.Is(err, unix.ENOENT) {
			return true, nil
		}
		if err != nil || !time.Now().Before(end) {
			return false, err
		}
	}
}
