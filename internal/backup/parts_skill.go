package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	dirCode    = "code"
	dirCommon  = "shared"
	partAside  = "aside"
	movesFile  = "moves.json"
	mostCode   = 4 << 20
	mostFiles  = 512
	fetchedPre = "fetched"
)

// ErrNotOffered answers Workspace.Offer for code that cannot be used now, so that the owner is not asked about it.
var ErrNotOffered = fmt.Errorf("the code in the backup does not work here now: %w", engine.ErrRefused)

// Workspace is what the skills and pages do for a part that is put back.
type Workspace interface {
	// Here answers the skills and pages there are now, and their names where they have one.
	Here(ctx context.Context) ([]WorkspacePart, error)
	// Offer asks the owner about code out of a backup and never uses it by itself. Code that is in use already is no question.
	Offer(ctx context.Context, work string, c PartCode) error
	// Unoffer takes that question back when it was not answered yet. It may be called again.
	Unoffer(ctx context.Context, work string) error
	// Swap runs f while nobody has a database or a stored file of it open.
	Swap(kind, what string, f func() error) error
}

type WorkspacePart struct{ Kind, What, Name string }

// PartCode is the code of a skill by the paths in its folder, with those of shared/ it loads under ../../shared/, or the
// one file of a page.
type PartCode struct {
	Kind, What string
	Files      map[string]string
}

type codePart struct{ kind, what, dir string }

func dataOwner(kind, what string) agentdata.Owner {
	if kind == partPage {
		return agentdata.Owner{Kind: agentdata.KindPage, ID: what}
	}
	return agentdata.Owner{Kind: "skill", ID: what}
}

// savedCode lists the skills and pages in a backup.
func (p *Popcan) savedCode(ctx context.Context, a engine.Area, snapshot string) ([]codePart, error) {
	tops, err := p.lookIn(ctx, a, snapshot, dirSkills)
	if err != nil {
		return nil, err
	}
	var out []codePart
	for _, top := range tops {
		if !top.Dir || !slices.Contains([]string{workspace.Apps, workspace.Sites, workspace.Workflows, workspace.Widgets, workspace.Services, workspace.Public}, top.Name) {
			continue
		}
		list, err := p.lookIn(ctx, a, snapshot, dirSkills+"/"+top.Name)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			dir := top.Name + "/" + e.Name
			if x, ok := codeAt(dir); e.Dir && ok {
				out = append(out, x)
			}
		}
	}
	return out, nil
}

func codeAt(dir string) (codePart, bool) {
	x := codePart{dir: dir}
	if name, ok := strings.CutPrefix(dir, workspace.Public+"/"); ok {
		pr, ok := workspace.ProgramAt(dir + "/" + workspace.WidgetEntry)
		x.kind, x.what = partPage, name
		return x, ok && pr.Name == name && dataOwner(x.kind, x.what).Valid()
	}
	m, ok := workspace.ModuleAt(dir)
	x.kind, x.what = partSkill, m.Slug
	return x, ok && dataOwner(x.kind, x.what).Valid()
}

func (p *Popcan) codeParts(ctx context.Context, it db.BackupItem, saved []codePart) ([]BackupPart, error) {
	w := p.workspace()
	if w == nil {
		return []BackupPart{}, nil
	}
	here, err := w.Here(ctx)
	if err != nil {
		return nil, err
	}
	bytes := map[string]int64{}
	for _, c := range decodeContents(it.Contents) {
		if c.Kind == ContentDatabase || c.Kind == ContentStorage {
			bytes[c.Owner] += c.Bytes
		}
	}
	out := make([]BackupPart, 0, len(saved))
	for _, s := range saved {
		x := BackupPart{Kind: s.kind, What: s.what, Bytes: bytes[dataOwner(s.kind, s.what).String()], Notes: []string{"draft"}}
		i := slices.IndexFunc(here, func(h WorkspacePart) bool { return h.Kind == s.kind && h.What == s.what })
		if x.Gone = i < 0; !x.Gone {
			x.Name = here[i].Name
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b BackupPart) int {
		return strings.Compare(a.Kind+" "+a.What, b.Kind+" "+b.What)
	})
	return out, nil
}

// codeWork puts one skill or page back: its data in place of what is here, its code as a question to the owner.
type codeWork struct {
	p          *Popcan
	id         string
	kind, what string
	w          Workspace
	it         db.BackupItem
	spot       db.BackupSpotsOfRow
	code       PartCode
	// brought has the files (false) and folders (true) of the backup, by the folder they go to.
	brought map[string]map[string]bool
}

func (c *codeWork) at(below ...string) string { return c.p.partDir(c.id, below...) }

// folders are where its data lies, by the paths in the data folder and in a backup.
func (c *codeWork) folders() []string {
	o := dataOwner(c.kind, c.what)
	out := []string{path.Join(dirData, o.Kind, o.ID)}
	if c.kind == partSkill && skillfiles.ValidSlug(c.what) {
		out = append(out, dirStorage+"/"+c.what)
	}
	return out
}

func (c *codeWork) look(ctx context.Context) error {
	fetched := c.at(fetchedPre)
	err := c.p.reads(ctx, c.spot, func(a engine.Area) error {
		saved, err := c.p.savedCode(ctx, a, c.spot.Snapshot)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(saved, func(x codePart) bool { return x.kind == c.kind && x.what == c.what })
		if i < 0 {
			return engine.ErrNotFound
		}
		if _, err := c.p.fetchPart(ctx, a, c.spot.Snapshot, dirSkills+"/"+saved[i].dir, filepath.Join(fetched, dirCode)); err != nil {
			return err
		}
		if err := c.read(ctx, a); err != nil {
			return err
		}
		for _, dir := range c.folders() {
			if _, err := c.p.fetchPart(ctx, a, c.spot.Snapshot, dir, filepath.Join(fetched, filepath.FromSlash(dir))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return c.checkData(ctx)
}

// read takes the code out of what came, and the files of shared/ it loads.
func (c *codeWork) read(ctx context.Context, a engine.Area) error {
	own, err := textsIn(c.at(fetchedPre, dirCode))
	if err != nil {
		return err
	}
	c.code = PartCode{Kind: c.kind, What: c.what, Files: own}
	if c.kind == partPage {
		if own[workspace.WidgetEntry] == "" {
			return ErrArchive
		}
		c.code.Files = map[string]string{workspace.WidgetEntry: own[workspace.WidgetEntry]}
		return nil
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(own)), func(s string) bool { return strings.Contains(s, "/"+workspace.Shared+"/") }) {
		return nil
	}
	if ok, err := c.p.fetchPart(ctx, a, c.spot.Snapshot, dirSkills+"/"+workspace.Shared, c.at(fetchedPre, dirCommon)); !ok {
		return err
	}
	common, err := textsIn(c.at(fetchedPre, dirCommon))
	if err != nil {
		return err
	}
	for name, text := range workspace.Closure(own, func(name string) (string, bool) { s, ok := common[name]; return s, ok }) {
		c.code.Files[workspace.SharedUp+name] = text
	}
	return nil
}

func textsIn(dir string) (map[string]string, error) {
	out, size := map[string]string{}, int64(0)
	err := filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		if size += st.Size(); !st.Mode().IsRegular() || len(out) == mostFiles || size > mostCode {
			return ErrArchive
		}
		if err := os.Chmod(at, 0o600); err != nil {
			return err
		}
		b, err := os.ReadFile(at)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) {
			return ErrArchive
		}
		name, err := filepath.Rel(dir, at)
		out[filepath.ToSlash(name)] = string(b)
		return err
	})
	return out, err
}

// checkData lets only the names of its owner in, no links, and databases that are whole.
func (c *codeWork) checkData(ctx context.Context) error {
	root, files, size := c.at(fetchedPre), 0, int64(0)
	for _, dir := range c.folders() {
		top := filepath.Join(root, filepath.FromSlash(dir))
		if _, err := os.Lstat(top); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := own(top); err != nil {
			return err
		}
		if err := filepath.WalkDir(top, func(at string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			st, err := d.Info()
			if err != nil {
				return err
			}
			name, err := filepath.Rel(root, at)
			if err != nil {
				return err
			}
			files, size = files+1, size+st.Size()
			switch name = filepath.ToSlash(name); {
			case !st.Mode().IsRegular() || !declaredName(name):
				return ErrArchive
			case files > c.p.lim.Entries || size > c.p.lim.Bytes:
				return ErrTooLarge
			case strings.HasPrefix(name, dirData+"/"):
				return soundDB(ctx, at)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if free := c.p.s.freeBytes(); free > 0 && free < c.size()+partSpare {
		return errNoRoom
	}
	return nil
}

func soundDB(ctx context.Context, file string) error {
	if err := checkDB(file); err != nil {
		return err
	}
	conn, err := readOnly(file)
	if err != nil {
		return ErrArchive
	}
	defer func() { _ = conn.Close() }()
	return whole(ctx, conn)
}

func (c *codeWork) size() int64 {
	n := int64(0)
	for _, dir := range c.folders() {
		n += sizeOf(c.p.at(filepath.FromSlash(dir)))
	}
	return n
}

// moves are written down before any folder is touched. Without them nothing was.
type moves struct {
	Dirs []moved `json:"dirs"`
}

type moved struct {
	Dir string `json:"dir"`
	Had bool   `json:"had"`
}

func (c *codeWork) keep(context.Context) error {
	return errors.Join(os.MkdirAll(c.at(dirKept), 0o700), c.p.s.sync(c.at()))
}

func (c *codeWork) put(ctx context.Context) (BackupTrouble, error) {
	here, err := c.w.Here(ctx)
	if err != nil {
		return "", err
	}
	trouble := BackupTrouble("")
	if err := c.w.Offer(ctx, c.id, c.code); err != nil {
		there := slices.ContainsFunc(here, func(h WorkspacePart) bool { return h.Kind == c.kind && h.What == c.what })
		if !there || !errors.Is(err, ErrNotOffered) {
			return "", err
		}
		// Its data is worth more than the wait for code that works.
		trouble = TroubleRefused
	}
	c.p.step("part offered")
	// The files of all skills are written behind one lock, so most of the work is done before it is taken.
	for _, dir := range c.folders() {
		if err := c.lay(dir); err != nil {
			return "", err
		}
		if strings.HasPrefix(dir, dirStorage+"/") && c.brought[dir] != nil {
			if _, err := c.fill(ctx, dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
		}
	}
	c.p.step("part laid")
	return trouble, c.w.Swap(c.kind, c.what, func() error { return c.swap(ctx) })
}

// swap puts folders in place that have what is here now with the files of the backup over it.
func (c *codeWork) swap(ctx context.Context) error {
	var m moves
	for _, dir := range c.folders() {
		if c.brought[dir] == nil {
			continue
		}
		had, err := c.fill(ctx, dir)
		if err != nil {
			return err
		}
		m.Dirs = append(m.Dirs, moved{Dir: dir, Had: had})
	}
	if err := writeNote(c.at(movesFile), m, c.p.s.sync, c.p.s.rename); err != nil {
		return err
	}
	c.p.step("part ready")
	for _, x := range m.Dirs {
		if x.Had {
			if err := c.move(c.p.at(filepath.FromSlash(x.Dir)), c.at(dirKept, filepath.FromSlash(x.Dir))); err != nil {
				return err
			}
			c.p.step("part set aside")
		}
		if err := c.move(c.at(dirNew, filepath.FromSlash(x.Dir)), c.p.at(filepath.FromSlash(x.Dir))); err != nil {
			return err
		}
		c.p.step("part placed")
	}
	return nil
}

func (c *codeWork) move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return errors.Join(c.p.s.rename(from, to), c.p.s.sync(filepath.Dir(from)), c.p.s.sync(filepath.Dir(to)))
}

// lay begins the folder that takes the place of dir with what the backup has of it.
func (c *codeWork) lay(dir string) error {
	from, to := c.at(fetchedPre, filepath.FromSlash(dir)), c.at(dirNew, filepath.FromSlash(dir))
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := c.p.s.rename(from, to); err != nil {
		return err
	}
	has := map[string]bool{}
	if c.brought == nil {
		c.brought = map[string]map[string]bool{}
	}
	c.brought[dir] = has
	return filepath.WalkDir(to, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(to, at)
		has[filepath.ToSlash(name)] = d.IsDir()
		return err
	})
}

// fill adds what is in dir now, and says whether there is such a folder. Again it only follows what changed since.
func (c *codeWork) fill(ctx context.Context, dir string) (bool, error) {
	now, to, has := c.p.at(filepath.FromSlash(dir)), c.at(dirNew, filepath.FromSlash(dir)), c.brought[dir]
	st, err := os.Lstat(now)
	there := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) || there && !st.IsDir() {
		return false, errors.Join(err, ErrInvalid)
	}
	root, err := os.OpenRoot(to)
	if err != nil {
		return false, err
	}
	defer root.Close()
	stays := map[string]bool{}
	if there {
		err = filepath.WalkDir(now, func(at string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			name, err := filepath.Rel(now, at)
			if err != nil {
				return err
			}
			if name = filepath.ToSlash(name); replaced(has, name) {
				return nil
			}
			stays[name] = true
			return nil
		})
	}
	if err := errors.Join(err, dropOthers(root, has, stays)); err != nil {
		return there, err
	}
	for name := range stays {
		if err := follow(ctx, root, filepath.Join(now, filepath.FromSlash(name)), name); err != nil {
			return there, err
		}
	}
	return there, syncTree(to, c.p.s.sync)
}

// follow copies a file unless the copy made before is still like it.
func follow(ctx context.Context, root *os.Root, from, name string) error {
	st, err := os.Lstat(from)
	if err != nil {
		return err
	}
	switch old, err := root.Lstat(name); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case old.Mode().IsRegular() && old.Size() == st.Size() && old.ModTime().Equal(st.ModTime()):
		return nil
	default:
		if err := root.RemoveAll(name); err != nil {
			return err
		}
	}
	return copyInto(ctx, root, from, name)
}

func dropOthers(root *os.Root, has, stays map[string]bool) error {
	return fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if _, ours := has[name]; err != nil || d.IsDir() || ours || stays[name] {
			return err
		}
		return root.Remove(name)
	})
}

// replaced says that the backup has a file for name, for the database it is the log of or for a folder above it, or a
// folder of that name.
func replaced(has map[string]bool, name string) bool {
	for _, side := range agentdata.Sides {
		if of, ok := strings.CutSuffix(name, side); ok {
			if folder, ok := has[of]; ok && !folder {
				return true
			}
		}
	}
	if _, ok := has[name]; ok {
		return true
	}
	for at := path.Dir(name); at != "."; at = path.Dir(at) {
		if folder, ok := has[at]; ok && !folder {
			return true
		}
	}
	return false
}

func copyInto(ctx context.Context, root *os.Root, from, name string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err
	}
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, cut{ctx, in})
	return errors.Join(err, out.Close(), root.Chtimes(name, st.ModTime(), st.ModTime()))
}

// undo gives back the folders that were here. Each move is made once, so what a skill wrote after its folder was back
// stays, however often this runs.
func (c *codeWork) undo(ctx context.Context) error {
	var m moves
	if readNote(c.at(movesFile), &m) {
		if err := c.w.Swap(c.kind, c.what, func() error {
			for _, x := range m.Dirs {
				if err := c.giveBack(x); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return c.w.Unoffer(ctx, c.id)
}

func (c *codeWork) giveBack(x moved) error {
	if !slices.Contains(c.folders(), x.Dir) {
		return ErrInvalid
	}
	dir := filepath.FromSlash(x.Dir)
	now, was, aside := c.p.at(dir), c.at(dirKept, dir), c.at(partAside, dir)
	is := func(at string) bool {
		_, err := os.Lstat(at)
		return err == nil
	}
	if x.Had && !is(was) || !x.Had && (is(c.at(dirNew, dir)) || is(aside)) {
		return nil
	}
	if is(now) {
		if err := errors.Join(os.RemoveAll(aside), c.move(now, aside)); err != nil {
			return err
		}
		c.p.step("part taken away")
	}
	if !x.Had {
		return nil
	}
	err := c.move(was, now)
	c.p.step("part given back")
	return err
}
