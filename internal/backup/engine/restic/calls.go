package restic

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	// answers is the most the program may answer to a question.
	answers = 64 << 20
	// mostLost is how many broken snapshots are looked for one by one, mostNamed how many ids one command may name.
	mostLost  = 32
	mostNamed = 1000
)

func (e *Engine) Init(ctx context.Context, a engine.Area, like *engine.Area) error {
	j := on(a, true, "init", "--json")
	j.look = true
	if like != nil {
		if err := engine.CheckPair(a, *like); err != nil {
			return err
		}
		if err := open(*like); err != nil {
			return err
		}
		j.from(*like)
		j.Args = append(j.Args, engine.Text("--copy-chunker-params"))
	} else if err := a.Check(); err != nil {
		return err
	}
	if a.Reach.Folder != "" {
		if err := made(a.Reach.Folder); err != nil {
			return err
		}
	}
	return e.run(ctx, j)
}

func (e *Engine) ask(ctx context.Context, j job, into any) error {
	k := &kept{limit: answers}
	j.out = k
	if err := e.run(ctx, j); err != nil {
		return err
	}
	if json.Unmarshal(k.b, into) != nil {
		return engine.ErrFailed
	}
	return nil
}

func ready(a engine.Area) error {
	if err := a.Check(); err != nil {
		return err
	}
	return open(a)
}

func (e *Engine) Keys(ctx context.Context, a engine.Area) ([]engine.Key, error) {
	if err := ready(a); err != nil {
		return nil, err
	}
	var got []struct {
		ID      string `json:"id"`
		Name    string `json:"userName"`
		At      string `json:"created"`
		Current bool   `json:"current"`
	}
	j := on(a, false, "key", "list", "--json")
	j.look = true
	if err := e.ask(ctx, j, &got); err != nil {
		return nil, err
	}
	out := make([]engine.Key, 0, len(got))
	for _, k := range got {
		at, _ := time.Parse(time.DateTime, k.At)
		out = append(out, engine.Key{ID: k.ID, Name: k.Name, At: at, Current: k.Current})
	}
	slices.SortFunc(out, func(a, b engine.Key) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}

var saved = regexp.MustCompile(`^saved new key with ID ([0-9a-f]{64})$`)

func (e *Engine) AddKey(ctx context.Context, a engine.Area, add engine.Secret, name string) (string, error) {
	if add.Empty() || strings.ContainsRune(name, 0) {
		return "", engine.ErrInvalid
	}
	if err := ready(a); err != nil {
		return "", err
	}
	j := on(a, true, "key", "add", "--host="+host, "--user="+name)
	j.look = true
	j.secret("--new-password-file", engine.NameNewKey, add)
	k := &kept{limit: answers}
	j.out = k
	if err := e.run(ctx, j); err != nil {
		return "", err
	}
	for line := range strings.Lines(string(k.b)) {
		if m := saved.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			return m[1], nil
		}
	}
	return "", engine.ErrFailed
}

func (e *Engine) RemoveKey(ctx context.Context, a engine.Area, id string) error {
	if err := errors.Join(engine.CheckIDs(id), a.Check()); err != nil {
		return err
	}
	if err := open(a); err != nil {
		return err
	}
	j := on(a, true, "key", "remove", id)
	j.look = true
	if err := e.run(ctx, j); !errors.Is(err, engine.ErrNotFound) {
		return err
	}
	return nil
}

func (e *Engine) Backup(ctx context.Context, a engine.Area, src engine.Source, tags []string, said func(engine.Progress)) (engine.Snapshot, error) {
	if err := errors.Join(a.Check(), src.Check(), engine.CheckTags(tags)); err != nil {
		return engine.Snapshot{}, err
	}
	if err := open(a); err != nil {
		return engine.Snapshot{}, err
	}
	j := on(a, true, "backup", "--json", "--host="+host, "--group-by=host")
	for _, t := range tags {
		j.Args = append(j.Args, engine.Text("--tag="+t))
	}
	if src.Anew {
		j.Args = append(j.Args, engine.Text("--force"))
	}
	if !src.At.IsZero() {
		j.Args = append(j.Args, engine.Text("--time="+src.At.UTC().Format(time.DateTime)))
	}
	if d := src.Dump; d != nil {
		j.Args = append(j.Args, text("--stdin-filename="+d.Name, "--stdin-from-command", "--")...)
		j.Args = append(j.Args, text(d.Command...)...)
	} else {
		if src.Folder != "" && there(src.Folder) != nil {
			return engine.Snapshot{}, engine.ErrSource
		}
		from := "."
		if src.Volume != "" {
			from = engine.VolumeFolder
		}
		j.Args = append(j.Args, engine.Text(from))
		j.Mounts = append(j.Mounts, engine.Mount{Name: engine.NameData, Folder: src.Folder, Volume: src.Volume})
		j.Dir = engine.NameData
	}
	var s engine.Snapshot
	unread, broke := map[string]bool{}, false
	j.said = func(m message) {
		switch {
		case m.Type == "error" && m.During == "archival":
			if len(unread) < answers>>10 {
				unread[m.Item] = true
			}
			broke = broke || src.Dump != nil && strings.Contains(m.Text, "command failed:")
		case m.Type == "status" && said != nil:
			said(m.Progress)
		case m.Type == "summary" && m.Snapshot != "":
			s = engine.Snapshot{ID: m.Snapshot, At: m.Start, Tags: slices.Clone(tags), Files: m.Files, Size: m.Bytes, Added: m.Added}
			if said != nil {
				said(m.Progress)
			}
		}
	}
	err := e.run(ctx, j)
	switch {
	case s.ID != "" && errors.Is(err, errPartly):
		s.Unread = max(len(unread), 1)
		return s, engine.ErrPartly
	case errors.Is(err, errPartly):
		return engine.Snapshot{}, engine.ErrFailed
	case broke && err != nil && !errors.Is(err, engine.ErrInterrupted):
		return engine.Snapshot{}, engine.ErrSource
	case err != nil:
		return engine.Snapshot{}, err
	case engine.CheckIDs(s.ID) != nil:
		return engine.Snapshot{}, engine.ErrFailed
	case src.Volume != "" && s.Files == 0:
		return engine.Snapshot{}, errors.Join(engine.ErrSource, e.Forget(ctx, a, []string{s.ID}))
	}
	return s, nil
}

type row struct {
	ID      string    `json:"id"`
	At      time.Time `json:"time"`
	Tags    []string  `json:"tags"`
	Summary summary   `json:"summary"`
}

func (e *Engine) List(ctx context.Context, a engine.Area) ([]engine.Snapshot, error) {
	if err := ready(a); err != nil {
		return nil, err
	}
	got, _, err := e.snapshots(ctx, a, nil)
	if errors.Is(err, engine.ErrDamaged) {
		got, err = e.readable(ctx, a, err)
	}
	if err != nil && !errors.Is(err, engine.ErrDamaged) {
		return nil, err
	}
	out := make([]engine.Snapshot, 0, len(got))
	for _, r := range got {
		out = append(out, engine.Snapshot{ID: r.ID, At: r.At, Tags: r.Tags, Files: number(r.Summary.Files), Size: number(r.Summary.Size), Added: number(r.Summary.Added)})
	}
	slices.SortFunc(out, func(a, b engine.Snapshot) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID)) })
	return out, err
}

// unloaded names a snapshot whose file is broken, by the first letters of its id.
var unloaded = regexp.MustCompile(`failed to load snapshot ([0-9a-f]{8,64}):`)

func (e *Engine) snapshots(ctx context.Context, a engine.Area, ids []string) (got []row, broken string, err error) {
	j := on(a, false, append([]string{"snapshots", "--json"}, ids...)...)
	j.look = true
	j.said = func(m message) {
		if s := unloaded.FindStringSubmatch(m.Text); s != nil {
			broken = s[1]
		}
	}
	err = e.ask(ctx, j, &got)
	return got, broken, err
}

// readable lists what is left when one broken file ends the list of all. It answers why beside it.
func (e *Engine) readable(ctx context.Context, a engine.Area, why error) ([]row, error) {
	var ids []string
	l := &lines{take: func(s string) {
		if engine.CheckIDs(s) == nil {
			ids = append(ids, s)
		}
	}}
	j := on(a, false, "list", "snapshots")
	j.look, j.out = true, l
	if err := e.run(ctx, j); err != nil {
		return nil, err
	}
	l.end()
	for range mostLost {
		if len(ids) == 0 || len(ids) > mostNamed {
			return nil, why
		}
		got, broken, err := e.snapshots(ctx, a, ids)
		if err == nil {
			return got, why
		}
		if !errors.Is(err, engine.ErrDamaged) {
			return nil, err
		}
		was := len(ids)
		if ids = slices.DeleteFunc(ids, func(id string) bool { return broken != "" && strings.HasPrefix(id, broken) }); len(ids) == was {
			return nil, why
		}
	}
	return nil, why
}

func inside(name string) string { return path.Clean("/" + name) }

// node finds one file in the answer of ls.
type node struct {
	name string
	file bool
	size uint64
}

func (n *node) line(s string) {
	var w struct {
		Type string `json:"type"`
		Path string `json:"path"`
		Size uint64 `json:"size"`
	}
	if json.Unmarshal([]byte(s), &w) == nil && w.Path == n.name && w.Type == "file" {
		n.file, n.size = true, w.Size
	}
}

func (e *Engine) Read(ctx context.Context, a engine.Area, snapshot, name string, limit int64) ([]byte, error) {
	if err := errors.Join(engine.CheckIDs(snapshot), a.Check()); err != nil {
		return nil, err
	}
	if err := open(a); err != nil {
		return nil, err
	}
	// The program answers a folder as an archive, so what the name is has to be asked first.
	n := &node{name: inside(name)}
	l := &lines{take: n.line}
	j := on(a, false, "ls", "--json", snapshot, n.name)
	j.out = l
	if err := e.run(ctx, j); err != nil {
		return nil, err
	}
	l.end()
	if !n.file {
		return nil, engine.ErrNotFound
	}
	if number(n.size) > limit {
		return nil, engine.ErrTooLarge
	}
	k := &kept{limit: limit}
	j = on(a, false, "dump", "--json", snapshot, n.name)
	j.out = k
	if err := e.run(ctx, j); err != nil {
		return nil, err
	}
	if int64(len(k.b)) != number(n.size) {
		return nil, engine.ErrFailed
	}
	return k.b, nil
}

// folderList finds what is directly in one folder in the answer of ls.
type folderList struct {
	folder string
	limit  int
	found  bool
	out    []engine.Entry
	over   bool
}

func (f *folderList) line(s string) {
	var w struct {
		Type string `json:"type"`
		Path string `json:"path"`
		Size uint64 `json:"size"`
		UID  uint32 `json:"uid"`
	}
	if json.Unmarshal([]byte(s), &w) != nil || w.Path == "" || w.Type == "" {
		return
	}
	at := inside(w.Path)
	switch {
	case at == f.folder:
		f.found = w.Type == "dir"
	case path.Dir(at) != f.folder:
	case len(f.out) == f.limit:
		f.over = true
	default:
		f.out = append(f.out, engine.Entry{Name: path.Base(at), Dir: w.Type == "dir", Size: number(w.Size), UID: int(w.UID)})
	}
}

var _ engine.Looker = (*Engine)(nil)

func (e *Engine) Look(ctx context.Context, a engine.Area, snapshot, folder string, limit int) ([]engine.Entry, error) {
	if limit < 1 {
		return nil, engine.ErrInvalid
	}
	if err := errors.Join(engine.CheckIDs(snapshot), a.Check()); err != nil {
		return nil, err
	}
	if err := open(a); err != nil {
		return nil, err
	}
	f := &folderList{folder: inside(folder), limit: limit, found: inside(folder) == "/", out: []engine.Entry{}}
	l := &lines{take: f.line}
	j := on(a, false, "ls", "--json", snapshot, f.folder)
	j.out = l
	if err := e.run(ctx, j); err != nil {
		return nil, err
	}
	l.end()
	switch {
	case !f.found:
		return nil, engine.ErrNotFound
	case f.over:
		return nil, engine.ErrTooLarge
	}
	return f.out, nil
}

func (e *Engine) Restore(ctx context.Context, a engine.Area, snapshot, folder string, to engine.Target, said func(engine.Progress)) error {
	if err := errors.Join(engine.CheckIDs(snapshot), a.Check(), to.Check()); err != nil {
		return err
	}
	if err := open(a); err != nil {
		return err
	}
	if to.Folder != "" {
		if err := made(to.Folder); err != nil {
			return err
		}
	}
	if below := inside(folder); below != "/" {
		snapshot += ":" + below
	}
	j := on(a, false, "restore", "--json", "--sparse", "--verify", snapshot)
	if to.Volume != "" {
		// Only the kernel's own policy may set this label, and the attributes after it are lost with it.
		j.Args = append(j.Args, engine.Text("--exclude-xattr=security.selinux"))
	}
	j.Args = append(j.Args, named("--target", engine.NameData))
	j.Mounts = append(j.Mounts, engine.Mount{Name: engine.NameData, Folder: to.Folder, Volume: to.Volume, Write: true})
	j.reads = true
	j.said = func(m message) {
		if said != nil && (m.Type == "status" || m.Type == "summary") {
			said(m.Progress)
		}
	}
	return e.run(ctx, j)
}

func (e *Engine) Forget(ctx context.Context, a engine.Area, ids []string) error {
	if err := errors.Join(engine.CheckIDs(ids...), a.Check()); err != nil {
		return err
	}
	if err := open(a); err != nil || len(ids) == 0 {
		return err
	}
	forget := func() error {
		err := e.run(ctx, on(a, true, append([]string{"forget"}, ids...)...))
		if errors.Is(err, errPartly) && !errors.Is(err, engine.ErrPlaceGone) {
			return engine.ErrRefused
		}
		return err
	}
	if err := forget(); !errors.Is(err, engine.ErrNotFound) {
		return err
	}
	// One that is gone keeps the program from removing the others.
	all, err := e.List(ctx, a)
	if err != nil {
		return err
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		return !slices.ContainsFunc(all, func(s engine.Snapshot) bool { return s.ID == id })
	})
	if len(ids) == 0 {
		return nil
	}
	return forget()
}

func (e *Engine) Prune(ctx context.Context, a engine.Area) error {
	if err := ready(a); err != nil {
		return err
	}
	return e.run(ctx, on(a, true, "prune"))
}

func (e *Engine) Size(ctx context.Context, a engine.Area) (int64, error) {
	if err := ready(a); err != nil {
		return 0, err
	}
	var got struct {
		Size uint64 `json:"total_size"`
	}
	if err := e.ask(ctx, on(a, false, "stats", "--mode=raw-data", "--json"), &got); err != nil {
		return 0, err
	}
	return number(got.Size), nil
}

func (e *Engine) Check(ctx context.Context, a engine.Area, part, of int) (engine.Report, error) {
	if of < 0 || of > engine.MostParts || of > 0 && (part < 1 || part > of) {
		return engine.Report{}, engine.ErrInvalid
	}
	if err := ready(a); err != nil {
		return engine.Report{}, err
	}
	words := []string{"check"}
	if of > 0 {
		words = append(words, "--read-data-subset="+strconv.Itoa(part)+"/"+strconv.Itoa(of))
	} else if a.Reach.URL != "" {
		words = append(words, "--with-cache")
	}
	var r engine.Report
	var unread error
	j := on(a, false, words...)
	j.said = func(m message) {
		if s := wounded.FindStringSubmatch(m.Text); s != nil {
			r.Snapshots = append(r.Snapshots, s[1])
		} else if s, ok := strings.CutPrefix(m.Text, "restic repair packs "); ok {
			r.Packs = idsIn(s)
		} else if s, ok := strings.CutPrefix(m.Text, "restic repair snapshots --forget "); ok {
			r.Lost = idsIn(s)
		}
		r.Index = r.Index || strings.HasPrefix(m.Text, "The repository index is damaged")
		if strings.HasPrefix(m.Text, "download error: ") {
			unread = cmp.Or(unread, meaning(m.Text))
		}
	}
	if err := e.run(ctx, j); !errors.Is(err, engine.ErrDamaged) {
		return engine.Report{}, err
	}
	if r.Clean() && (errors.Is(unread, engine.ErrRefused) || errors.Is(unread, engine.ErrPlaceGone)) {
		return engine.Report{}, unread
	}
	if a.Reach.URL != "" {
		// A place that began to refuse on the way looks like damage.
		if _, err := e.Keys(ctx, a); err != nil {
			return engine.Report{}, err
		}
	}
	slices.Sort(r.Packs)
	slices.Sort(r.Lost)
	r.Snapshots = append(r.Snapshots, r.Lost...)
	switch {
	case r.Index:
	case len(r.Packs) > 0:
		r.Snapshots = append(r.Snapshots, e.holding(ctx, a, r.Packs)...)
	case len(r.Snapshots) == 0:
		r.Snapshots = e.lacking(ctx, a)
	}
	if ctx.Err() != nil {
		return engine.Report{}, cut(ctx)
	}
	slices.Sort(r.Snapshots)
	r.Snapshots = slices.Compact(r.Snapshots)
	r.Index = r.Index || r.Clean()
	return r, engine.ErrDamaged
}

func idsIn(s string) []string {
	return slices.DeleteFunc(strings.Fields(s), func(id string) bool { return engine.CheckIDs(id) != nil })
}

var (
	wounded = regexp.MustCompile(`^snapshot error ([0-9a-f]{64}):`)
	header  = regexp.MustCompile(`^snapshot ([0-9a-f]{8}) of `)
)

func (e *Engine) holding(ctx context.Context, a engine.Area, packs []string) (out []string) {
	for some := range slices.Chunk(packs, 100) {
		var got []struct {
			Snapshot string `json:"snapshot"`
		}
		if e.ask(ctx, on(a, false, append([]string{"find", "--json", "--pack"}, some...)...), &got) != nil {
			continue
		}
		for _, x := range got {
			if engine.CheckIDs(x.Snapshot) == nil && !slices.Contains(out, x.Snapshot) {
				out = append(out, x.Snapshot)
			}
		}
	}
	return out
}

func (e *Engine) lacking(ctx context.Context, a engine.Area) (out []string) {
	at, short := "", map[string]bool{}
	l := &lines{take: func(s string) {
		if m := header.FindStringSubmatch(s); m != nil {
			at = m[1]
		} else if at != "" && strings.HasPrefix(s, "would ") && !strings.HasPrefix(s, "would modify") {
			short[at] = true
		}
	}}
	j := on(a, false, "repair", "snapshots", "--dry-run")
	j.out = l
	if e.run(ctx, j) != nil {
		return nil
	}
	l.end()
	all, err := e.List(ctx, a)
	if err != nil {
		return nil
	}
	for _, s := range all {
		if len(s.ID) >= 8 && short[s.ID[:8]] {
			out = append(out, s.ID)
		}
	}
	return out
}

func (e *Engine) Repair(ctx context.Context, a engine.Area, r engine.Report) error {
	if err := errors.Join(engine.CheckIDs(r.Packs...), engine.CheckIDs(r.Lost...), a.Check()); err != nil {
		return err
	}
	if err := open(a); err != nil {
		return err
	}
	if r.Index {
		if err := e.run(ctx, on(a, true, "repair", "index")); err != nil {
			return err
		}
	}
	for some := range slices.Chunk(r.Packs, 1000) {
		if err := e.run(ctx, on(a, true, append([]string{"repair", "packs"}, some...)...)); err != nil {
			return err
		}
	}
	return e.unlist(ctx, a, r.Lost)
}

// unlist removes the files of snapshots that cannot be read. One that opens after all stays: the program would change it.
func (e *Engine) unlist(ctx context.Context, a engine.Area, ids []string) error {
	for _, id := range ids {
		// The kept cache would hide the damage.
		j := on(a, false, "snapshots", "--json", "--no-cache", id)
		j.look = true
		var got []row
		if err := e.ask(ctx, j, &got); err == nil || errors.Is(err, engine.ErrNotFound) {
			continue
		} else if !errors.Is(err, engine.ErrDamaged) {
			return err
		}
		if err := e.run(ctx, on(a, true, "repair", "snapshots", "--no-cache", "--forget", id)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) Copy(ctx context.Context, from, to engine.Area, ids []string) error {
	if err := errors.Join(engine.CheckPair(from, to), engine.CheckIDs(ids...)); err != nil {
		return err
	}
	if err := open(from, to); err != nil || len(ids) == 0 {
		return err
	}
	// Without a lock is only the area it reads from.
	j := on(to, true, append([]string{"copy", "--no-lock"}, ids...)...)
	j.from(from)
	return e.run(ctx, j)
}

func (e *Engine) Unlock(ctx context.Context, a engine.Area) error {
	if err := ready(a); err != nil {
		return err
	}
	j := on(a, true, "unlock", "--remove-all")
	j.look = true
	return e.run(ctx, j)
}
