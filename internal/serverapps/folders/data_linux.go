package folders

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	uploads      = ".uploads"
	uploadLives  = 24 * time.Hour
	maxNames     = 20000
	noteEnd      = ".json"
	maxDataNote  = 64 << 10
	dataLeftFree = 512 << 20
)

// sending is the note beside an upload.
type sending struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Over bool   `json:"over"`
}

func (t tree) data(j Data, in io.Reader) (run.DataAnswer, error) {
	if p, err := parts(j.App); err != nil || len(p) != 1 || j.Check() != nil || j.Length < 0 || j.Length > run.MaxDataPart {
		return run.DataAnswer{}, ErrJob
	}
	fd, _, err := walk(t.apps, j.App, 0)
	if err != nil {
		return run.DataAnswer{}, err
	}
	_ = unix.Close(fd)
	if j.Do == run.DataList {
		return t.folder(j.App, j.Path)
	}
	apps, err := os.OpenRoot(t.apps)
	if err != nil {
		return run.DataAnswer{}, err
	}
	defer apps.Close()
	at := j.App + uploads
	if j.Do == run.DataBegin {
		if err := apps.Mkdir(at, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return run.DataAnswer{}, err
		}
	}
	root, err := apps.OpenRoot(at)
	if err != nil {
		return run.DataAnswer{}, err
	}
	defer root.Close()
	hold, err := root.Open(".")
	if err != nil {
		return run.DataAnswer{}, err
	}
	defer hold.Close()
	if err := unix.Flock(int(hold.Fd()), unix.LOCK_EX); err != nil {
		return run.DataAnswer{}, err
	}
	waiting, err := t.waiting(root)
	if err != nil {
		return run.DataAnswer{}, err
	}
	if j.Do == run.DataBegin {
		return t.begin(root, int(hold.Fd()), j, waiting)
	}
	s, err := noted(root, j.ID)
	if err != nil {
		return run.DataAnswer{}, err
	}
	i, err := root.Lstat(j.ID)
	if err != nil {
		return run.DataAnswer{}, err
	}
	out := run.DataAnswer{Path: s.Path, Size: s.Size, Done: i.Size()}
	switch j.Do {
	case run.DataPart:
		// A part that came whole and whose answer got lost is sent once more.
		if j.At+j.Length == out.Done && j.Length > 0 {
			return out, nil
		}
		if j.At != out.Done || j.At+j.Length > s.Size {
			return out, ErrPart
		}
		out.Done, err = add(root, j, in)
	case run.DataFinish:
		if out.Done != s.Size {
			return out, ErrPart
		}
		if err := t.finish(root, int(hold.Fd()), j, s); err != nil {
			return out, err
		}
		return t.folder(j.App, path.Dir(s.Path))
	case run.DataDrop:
		err = drop(root, j.ID)
	}
	return out, err
}

func noted(root *os.Root, id string) (sending, error) {
	var s sending
	b, err := root.ReadFile(id + noteEnd)
	if err != nil {
		return s, err
	}
	if len(b) > maxDataNote || json.Unmarshal(b, &s) != nil || !run.ValidDataPath(s.Path) {
		return s, ErrJob
	}
	return s, nil
}

func drop(root *os.Root, id string) error {
	return errors.Join(root.RemoveAll(id), root.RemoveAll(id+noteEnd))
}

// forget drops the uploads of all apps nobody went on with. What cannot go now is tried again with the next look.
func (t tree) forget() {
	apps, err := os.OpenRoot(t.apps)
	if err != nil {
		return
	}
	defer apps.Close()
	list, err := fs.ReadDir(apps.FS(), ".")
	if err != nil {
		return
	}
	for _, e := range list {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), uploads) {
			continue
		}
		root, err := apps.OpenRoot(e.Name())
		if err != nil {
			continue
		}
		if hold, err := root.Open("."); err == nil {
			if unix.Flock(int(hold.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
				_, _ = t.waiting(root)
			}
			_ = hold.Close()
		}
		_ = root.Close()
	}
}

// waiting drops what nobody went on with and answers how many bytes the others still bring.
func (t tree) waiting(root *os.Root) (int64, error) {
	list, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return 0, err
	}
	var sum int64
	for _, e := range list {
		id := strings.TrimSuffix(e.Name(), noteEnd)
		i, err := root.Lstat(id)
		if err != nil || time.Since(i.ModTime()) >= uploadLives {
			if err := drop(root, id); err != nil {
				return 0, err
			}
			continue
		}
		if id == e.Name() {
			continue
		}
		if s, err := noted(root, id); err == nil {
			sum += max(s.Size-i.Size(), 0)
		}
	}
	return sum, nil
}

func (t tree) begin(root *os.Root, fd int, j Data, waiting int64) (run.DataAnswer, error) {
	free, err := freeAt(fd)
	if err != nil {
		return run.DataAnswer{}, err
	}
	if j.Size > free-waiting-dataLeftFree {
		return run.DataAnswer{}, ErrFull
	}
	to, base, err := t.at(j.App + "/" + j.Path)
	switch {
	case errors.Is(err, unix.ENOENT):
	case err != nil:
		return run.DataAnswer{}, err
	default:
		_, err := placeFor(to, base, j.Over)
		_ = unix.Close(to)
		if err != nil {
			return run.DataAnswer{}, err
		}
	}
	b, err := json.Marshal(sending{j.Path, j.Size, j.Over})
	if err != nil {
		return run.DataAnswer{}, err
	}
	for name, text := range map[string][]byte{j.ID: nil, j.ID + noteEnd: b} {
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return run.DataAnswer{}, err
		}
		_, err = f.Write(text)
		if err = errors.Join(err, f.Close()); err != nil {
			return run.DataAnswer{}, err
		}
	}
	return run.DataAnswer{Path: j.Path, Size: j.Size}, nil
}

func add(root *os.Root, j Data, in io.Reader) (int64, error) {
	f, err := root.OpenFile(j.ID, os.O_WRONLY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return j.At, err
	}
	defer f.Close()
	if _, err := f.Seek(j.At, io.SeekStart); err != nil {
		return j.At, err
	}
	n, err := io.Copy(f, io.LimitReader(in, j.Length+1))
	if err == nil && n != j.Length {
		err = ErrJob
	}
	if err != nil {
		if errors.Is(err, unix.ENOSPC) {
			err = ErrFull
		}
		return j.At, errors.Join(err, f.Truncate(j.At))
	}
	return j.At + n, nil
}

// placeFor looks at what has the name now. Only a plain file is ever replaced.
func placeFor(dir int, base string, over bool) (*unix.Stat_t, error) {
	var st unix.Stat_t
	err := unix.Fstatat(dir, base, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !over || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, ErrThere
	}
	return &st, nil
}

func (t tree) finish(root *os.Root, from int, j Data, s sending) error {
	parent, err := t.lead(path.Join(j.App, path.Dir(s.Path)))
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(parent) }()
	base := path.Base(s.Path)
	was, err := placeFor(parent, base, s.Over)
	if err != nil {
		return err
	}
	owner, mode := was, uint32(0o644)
	if was == nil {
		owner = &unix.Stat_t{}
		if err := unix.Fstat(parent, owner); err != nil {
			return err
		}
	} else {
		mode = uint32(was.Mode) & 0o777
	}
	f, err := root.OpenFile(j.ID, os.O_WRONLY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	err = errors.Join(unix.Fchown(int(f.Fd()), int(owner.Uid), int(owner.Gid)), unix.Fchmod(int(f.Fd()), mode), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	flags := uint(unix.RENAME_NOREPLACE)
	if was != nil {
		flags = 0
	}
	if err := unix.Renameat2(from, j.ID, parent, base, flags); errors.Is(err, unix.EEXIST) || errors.Is(err, unix.EISDIR) {
		return ErrThere
	} else if err != nil {
		return err
	}
	return root.Remove(j.ID + noteEnd)
}

func freeAt(fd int) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Fstatfs(fd, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}

// folder lists files and folders. Links and whatever else an app made are left out.
func (t tree) folder(app, name string) (run.DataAnswer, error) {
	out := run.DataAnswer{Path: name, Entries: []run.DataEntry{}}
	fd, _, err := walk(t.apps, path.Join(app, name), 0)
	if err != nil {
		return out, err
	}
	defer func() { _ = unix.Close(fd) }()
	if out.Free, err = freeAt(fd); err != nil {
		return out, err
	}
	names, err := list(fd, maxNames)
	if err != nil {
		return out, err
	}
	out.More = len(names) == maxNames
	slices.Sort(names)
	for _, n := range names {
		var st unix.Stat_t
		if name == "." && n == spec.KeptDir || !utf8.ValidString(n) || unix.Fstatat(fd, n, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
			continue
		}
		kind := st.Mode & unix.S_IFMT
		if kind != unix.S_IFREG && kind != unix.S_IFDIR {
			continue
		}
		if len(out.Entries) == run.MaxDataNames {
			out.More = true
			break
		}
		e := run.DataEntry{Name: n, Folder: kind == unix.S_IFDIR, At: time.Unix(st.Mtim.Unix()).Unix()}
		if !e.Folder {
			e.Size = st.Size
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}
