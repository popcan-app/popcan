package workspace

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

const (
	// Generated is the folder with the files Popcan writes for agents.
	Generated = ".popcan"

	MaxArchiveFile  = 512 << 10
	MaxArchiveBytes = 256 << 20
	MaxArchiveItems = 40_000
)

var ErrArchive = errors.New("workspace: the files that came back cannot be read")

// Folders are the folders of a checkout an agent writes in.
var Folders = []string{
	Apps, Sites, Workflows, Shared, Tasks, Widgets, Pages, Public,
	Agents + "/rules", Agents + "/skills", Agents + "/workflows",
}

// File is one file of a checkout. An agent cannot write a ReadOnly one.
type File struct {
	Path     string
	Text     string
	ReadOnly bool
}

// Listing is what a checkout holds after an agent worked in it.
type Listing struct {
	Files map[string]string
	// Refused are the entries that cannot be files of the workspace, each with the reason.
	Refused map[string]string
}

// Changes bring a checkout in line with the draft again. Refused names what the draft did not take, with the reasons.
type Changes struct {
	Put     []File
	Remove  []string
	Refused []string
}

// Pack writes files as a tar. The root, .agents and .popcan belong to root, so an agent that runs as uid
// cannot put a file there; it owns every other folder.
func Pack(files []File, folders []string, uid, gid int) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	made := map[string]bool{".": true}
	var mkdir func(dir string) error
	mkdir = func(dir string) error {
		if made[dir] {
			return nil
		}
		if err := mkdir(path.Dir(dir)); err != nil {
			return err
		}
		made[dir] = true
		h := &tar.Header{Typeflag: tar.TypeDir, Name: dir + "/", Mode: 0o755, Uid: uid, Gid: gid, ModTime: time.Unix(0, 0)}
		if dir == Agents || inFolder(dir, Generated) {
			h.Uid, h.Gid = 0, 0
		}
		return tw.WriteHeader(h)
	}
	for _, dir := range folders {
		if err := mkdir(dir); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		if err := mkdir(path.Dir(f.Path)); err != nil {
			return nil, err
		}
		h := &tar.Header{Typeflag: tar.TypeReg, Name: f.Path, Mode: 0o644, Uid: uid, Gid: gid, Size: int64(len(f.Text)), ModTime: time.Unix(0, 0)}
		if f.ReadOnly {
			h.Mode, h.Uid, h.Gid = 0o444, 0, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			return nil, err
		}
		if _, err := io.WriteString(tw, f.Text); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func inFolder(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

// tail counts the zero bytes a stream ended with: a whole tar ends with two empty blocks.
type tail struct {
	r     io.Reader
	zeros int
}

func (t *tail) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if kept := len(bytes.TrimRight(p[:n], "\x00")); kept > 0 {
		t.zeros = n - kept
	} else {
		t.zeros += n
	}
	return n, err
}

// below is the path of an entry under top, "" for top itself.
func below(name, top string) (string, bool) {
	if name == top || name == strings.TrimSuffix(top, "/") && name != "" {
		return "", true
	}
	p, inside := strings.CutPrefix(strings.TrimSuffix(name, "/"), top)
	if !inside || p == "" || path.Clean(p) != p || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsRune(p, 0) {
		return "", false
	}
	return p, true
}

// Unpack reads the tar an engine makes of the folder root. Podman names the entries of a container that is paused or
// stopped from "/" instead of root/, so an archive whose first entry is the folder "/" has all its paths below it. The
// archive is untrusted: one that is cut short, too big, names a path outside the folder or mixes the two forms fails as
// a whole, and an entry that is not a plain file is refused.
func Unpack(r io.Reader, root string) (Listing, error) {
	out := Listing{Files: map[string]string{}, Refused: map[string]string{}}
	end := &tail{r: r}
	tr := tar.NewReader(end)
	seen := map[string]bool{}
	top := root + "/"
	var total int64
	for items := 0; ; items++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Listing{}, fmt.Errorf("%w: it is damaged", ErrArchive)
		}
		if items >= MaxArchiveItems {
			return Listing{}, fmt.Errorf("%w: too many files", ErrArchive)
		}
		if items == 0 && h.Name == "/" && h.Typeflag == tar.TypeDir {
			top = "/"
		}
		p, ok := below(h.Name, top)
		if !ok {
			return Listing{}, fmt.Errorf("%w: a path outside the workspace", ErrArchive)
		}
		if seen[p] {
			return Listing{}, fmt.Errorf("%w: a file is in it twice", ErrArchive)
		}
		seen[p] = true
		if total += max(h.Size, 0); h.Size < 0 || total > MaxArchiveBytes {
			return Listing{}, fmt.Errorf("%w: too big", ErrArchive)
		}
		switch {
		case h.Typeflag == tar.TypeDir:
		case p == "":
			return Listing{}, fmt.Errorf("%w: it is not a folder", ErrArchive)
		case h.Typeflag != tar.TypeReg:
			out.Refused[p] = "is not a plain file"
		case h.Size > MaxArchiveFile:
			out.Refused[p] = fmt.Sprintf("is over %d KiB", MaxArchiveFile>>10)
		default:
			b, err := io.ReadAll(io.LimitReader(tr, MaxArchiveFile+1))
			if err != nil || int64(len(b)) != h.Size {
				return Listing{}, fmt.Errorf("%w: it is damaged", ErrArchive)
			}
			out.Files[p] = string(b)
		}
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(end, 1<<20)); err != nil || end.zeros < 1024 {
		return Listing{}, fmt.Errorf("%w: it is cut short", ErrArchive)
	}
	return out, nil
}

// Clash is a path of t that cannot stand beside p: the same name in another case, or a file where p needs a folder.
func Clash(t Tree, p string) (string, bool) {
	for other := range t {
		a, b := p, other
		for a != b {
			x, restA, moreA := strings.Cut(a, "/")
			y, restB, moreB := strings.Cut(b, "/")
			if x != y {
				if strings.EqualFold(x, y) {
					return other, true
				}
				break
			}
			if moreA != moreB {
				return other, true
			}
			a, b = restA, restB
		}
	}
	return "", false
}

// Placeholders are the files an agent may write where it may not make any. A checkout has an empty one for each the
// workspace does not have.
var Placeholders = []string{Notes, Manifest, Agents + "/" + Decisions}
