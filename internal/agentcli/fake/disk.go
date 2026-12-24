package fake

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
)

var ErrDenied = errors.New("permission denied")

type entry struct {
	kind  byte
	text  string
	owner int
	link  string
}

// Disk is /workspace of a run, with the owners of its files.
type Disk struct {
	mu  sync.Mutex
	uid int
	m   map[string]entry
	// Broken cuts the archives the server gets.
	Broken bool
	// open lets the user make files at the top, as in a shell.
	open bool
	// PackagesOpen says that /packages is not root's alone.
	PackagesOpen bool
	packages     *Disk
}

// Packages are the paths of /packages that are files, and Package reads one.
func (d *Disk) Packages() []string {
	d.mu.Lock()
	p := d.packages
	d.mu.Unlock()
	if p == nil {
		return nil
	}
	return p.Files()
}

func (d *Disk) Package(name string) (string, bool) {
	d.mu.Lock()
	p := d.packages
	d.mu.Unlock()
	if p == nil {
		return "", false
	}
	return p.Read(name)
}

func newDisk(user string) *Disk {
	u, _, _ := strings.Cut(user, ":")
	uid, _ := strconv.Atoi(u)
	return &Disk{uid: uid, m: map[string]entry{}}
}

func (d *Disk) extract(b []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		text, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		d.m[strings.TrimSuffix(h.Name, "/")] = entry{kind: h.Typeflag, text: string(text), owner: h.Uid}
	}
}

func (d *Disk) archive() []byte {
	var buf bytes.Buffer
	_ = d.pack(&buf, func(string) bool { return true }, path.Base(agentcli.WorkspaceDir))
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Broken {
		return buf.Bytes()[:buf.Len()/2]
	}
	return buf.Bytes()
}

func (d *Disk) pack(out io.Writer, with func(p string) bool, base string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	tw := tar.NewWriter(out)
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: base + "/", Mode: 0o755}); err != nil {
		return err
	}
	for _, p := range slices.Sorted(maps.Keys(d.m)) {
		if !with(p) {
			continue
		}
		e := d.m[p]
		h := &tar.Header{Typeflag: e.kind, Name: base + "/" + p, Linkname: e.link, Mode: 0o644, Uid: e.owner, Size: int64(len(e.text)), ModTime: time.Unix(0, 0)}
		if e.kind == tar.TypeDir {
			h.Name, h.Mode = h.Name+"/", 0o755
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := io.WriteString(tw, e.text); err != nil {
			return err
		}
	}
	return tw.Close()
}

func (d *Disk) remove(abs string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p, ok := strings.CutPrefix(abs, agentcli.WorkspaceDir+"/"); ok {
		delete(d.m, p)
	}
}

// Delete removes a file as the agent's user.
func (d *Disk) Delete(p string) { d.remove(path.Join(agentcli.WorkspaceDir, p)) }

// Files are the paths of the plain files, sorted.
func (d *Disk) Files() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for p, e := range d.m {
		if e.kind == tar.TypeReg {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

func (d *Disk) Read(p string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.m[p]
	return e.text, ok && e.kind == tar.TypeReg
}

// Write makes or changes a file as the agent's user.
func (d *Disk) Write(p, text string) error { return d.add(p, entry{kind: tar.TypeReg, text: text}) }

// Symlink puts a link where a CLI's file tools cannot.
func (d *Disk) Symlink(p, to string) error { return d.add(p, entry{kind: tar.TypeSymlink, link: to}) }

func (d *Disk) add(p string, e entry) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if old, ok := d.m[p]; ok {
		if old.owner != d.uid {
			return ErrDenied
		}
	} else if err := d.mkdir(path.Dir(p)); err != nil {
		return err
	}
	e.owner = d.uid
	d.m[p] = e
	return nil
}

func (d *Disk) mkdir(dir string) error {
	if dir == "." {
		if d.open {
			return nil
		}
		return ErrDenied
	}
	if e, ok := d.m[dir]; ok {
		if e.kind != tar.TypeDir || e.owner != d.uid {
			return ErrDenied
		}
		return nil
	}
	if err := d.mkdir(path.Dir(dir)); err != nil {
		return err
	}
	d.m[dir] = entry{kind: tar.TypeDir, owner: d.uid}
	return nil
}

// Begin says that a file tool starts and answers the id for Finish.
func (c *CLI) Begin(name, file string, writes bool) string {
	c.n++
	id := "file-" + strconv.Itoa(c.n)
	c.emit(line{Type: "use", ID: id, Name: name, Input: json.RawMessage(`{}`), File: file, Writes: writes})
	return id
}

func (c *CLI) Finish(id, text string, failed bool) {
	c.emit(line{Type: "result", ID: id, Text: text, Failed: failed})
}

// Write is the CLI's own file tool.
func (c *CLI) Write(p, text string) error {
	id := c.Begin("Write", path.Join(agentcli.WorkspaceDir, p), true)
	err := c.Disk.Write(p, text)
	if err != nil {
		c.Finish(id, err.Error(), true)
	} else {
		c.Finish(id, "written", false)
	}
	return err
}
