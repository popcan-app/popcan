package skills

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-billy/v5/util"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	MaxSkillFiles = 64
	MaxSkillBytes = 2 << 20
	MaxFileBytes  = 512 << 10
	MaxHistory    = 200
)

type Repo struct {
	mu  sync.Mutex
	r   *git.Repository
	fs  billy.Filesystem
	now func() time.Time
	dir string
	log *slog.Logger
}

type Commit struct {
	Hash    string `json:"hash"`
	Message string `json:"message"`
	Author  string `json:"author"`
	At      int64  `json:"at"`
	Pushed  bool   `json:"pushed"`
}

type FileDiff struct {
	Path   string `json:"path"`
	Status string `json:"status" enum:"added,modified,deleted"`
	Patch  string `json:"patch"`
}

func OpenRepo(dir string, now func() time.Time) (*Repo, error) {
	r, err := git.PlainOpen(dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, ErrStorage
		}
		r, err = git.PlainInit(dir, false)
	}
	if err != nil {
		return nil, ErrStorage
	}
	w, err := r.Worktree()
	if err != nil {
		return nil, ErrStorage
	}
	return &Repo{r: r, fs: w.Filesystem, now: now, dir: dir, log: slog.Default()}, nil
}

func MemoryRepo(now func() time.Time) *Repo {
	fs := memfs.New()
	r, _ := git.Init(memory.NewStorage(), fs)
	return &Repo{r: r, fs: fs, now: now, log: slog.Default()}
}

func (r *Repo) SetLog(l *slog.Logger) {
	if l != nil {
		r.log = l
	}
}

// Heal makes the worktree and the index match HEAD: files missing or changed on disk come back,
// untracked files and empty folders go, and an index the server cannot write (left by git run as
// another user) is rebuilt. Run at start; writes do the same after a failure.
func (r *Repo) Heal() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, err := r.r.Worktree()
	if err != nil {
		return r.fail("heal", err)
	}
	if !r.indexWritable() {
		r.log.Warn("skills: index not writable, rebuilding it from HEAD")
	} else if st, err := w.Status(); err != nil {
		return r.fail("heal", err)
	} else if !st.IsClean() {
		r.log.Warn("skills: worktree differs from HEAD, restoring it", "paths", len(st))
	}
	return r.restore()
}

func (r *Repo) indexPath() string {
	if r.dir == "" {
		return ""
	}
	return filepath.Join(r.dir, git.GitDirName, "index")
}

func (r *Repo) indexWritable() bool {
	p := r.indexPath()
	if p == "" {
		return true
	}
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	return f.Close() == nil
}

// restore resets the index and the worktree to HEAD and removes untracked files and empty folders.
func (r *Repo) restore() error {
	if !r.indexWritable() {
		if err := os.Remove(r.indexPath()); err != nil {
			return r.fail("restore", err)
		}
	}
	w, err := r.r.Worktree()
	if err != nil {
		return r.fail("restore", err)
	}
	c, err := r.head()
	if err != nil {
		return err
	}
	if c != nil {
		if err := w.Reset(&git.ResetOptions{Commit: c.Hash, Mode: git.HardReset}); err != nil {
			return r.fail("restore", err)
		}
	}
	if err := w.Clean(&git.CleanOptions{Dir: true}); err != nil {
		return r.fail("restore", err)
	}
	return nil
}

func (r *Repo) fail(op string, err error) error {
	r.log.Error("skills: repository write failed", "op", op, "err", err)
	return ErrStorage
}

// abort logs err, puts the worktree and the index back to HEAD and answers ErrStorage, so a write
// that failed halfway leaves nothing behind.
func (r *Repo) abort(op string, err error) error {
	_ = r.fail(op, err)
	if rerr := r.restore(); rerr != nil {
		r.log.Error("skills: restoring the worktree failed", "op", op)
	}
	return ErrStorage
}

// prepare runs before a write: an index the server cannot write is rebuilt from HEAD first.
func (r *Repo) prepare(op string) (*git.Worktree, error) {
	if !r.indexWritable() {
		r.log.Warn("skills: index not writable, rebuilding it from HEAD", "op", op)
		if err := r.restore(); err != nil {
			return nil, err
		}
	}
	w, err := r.r.Worktree()
	if err != nil {
		return nil, r.fail(op, err)
	}
	return w, nil
}

func ValidSlug(s string) bool {
	if s == "" || len(s) > MaxSlug || s[0] < 'a' || s[0] > 'z' || s == "types" {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && !strings.HasSuffix(s, "-")
}

func CheckFiles(files scripthost.Files) error {
	if len(files) == 0 || len(files) > MaxSkillFiles {
		return fmt.Errorf("%w: number of files", ErrInvalid)
	}
	total := 0
	for name, src := range files {
		if _, err := scripthost.CleanPath(name); err != nil {
			return fmt.Errorf("%w: file name", ErrInvalid)
		}
		if len(src) > MaxFileBytes {
			return fmt.Errorf("%w: file too large", ErrInvalid)
		}
		total += len(src)
	}
	if total > MaxSkillBytes {
		return fmt.Errorf("%w: skill too large", ErrInvalid)
	}
	if _, ok := files["index.ts"]; !ok {
		return fmt.Errorf("%w: index.ts missing", ErrInvalid)
	}
	return hiddenIn(files)
}

func (r *Repo) head() (*object.Commit, error) {
	ref, err := r.r.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrStorage
	}
	c, err := r.r.CommitObject(ref.Hash())
	if err != nil {
		return nil, ErrStorage
	}
	return c, nil
}

func validRev(rev string) bool {
	if len(rev) < 7 || len(rev) > 40 {
		return false
	}
	return strings.Trim(rev, "0123456789abcdef") == ""
}

func (r *Repo) commit(rev string) (*object.Commit, error) {
	if rev == "" {
		c, err := r.head()
		if err == nil && c == nil {
			return nil, ErrNotFound
		}
		return c, err
	}
	if !validRev(rev) {
		return nil, ErrNotFound
	}
	h, err := r.r.ResolveRevision(plumbing.Revision(rev))
	if err != nil {
		return nil, ErrNotFound
	}
	c, err := r.r.CommitObject(*h)
	if err != nil {
		return nil, ErrNotFound
	}
	return c, nil
}

func (r *Repo) Save(slug string, files scripthost.Files, msg, author string) (string, error) {
	if !ValidSlug(slug) {
		return "", ErrInvalid
	}
	if err := CheckFiles(files); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w, err := r.prepare("save")
	if err != nil {
		return "", err
	}
	var existing scripthost.Files
	if c, _ := r.head(); c != nil {
		existing, _ = r.filesAt(c, slug)
	}
	for name := range existing {
		if _, keep := files[name]; !keep {
			if err := r.remove(w, slug+"/"+name); err != nil {
				return "", r.abort("save", err)
			}
		}
	}
	if err := r.write(w, slug, files); err != nil {
		return "", r.abort("save", err)
	}
	return r.commitAll(w, "save", msg, author)
}

// remove drops a file from the index and the worktree; a file already gone from either is fine.
func (r *Repo) remove(w *git.Worktree, p string) error {
	if _, err := w.Remove(p); err != nil && !errors.Is(err, index.ErrEntryNotFound) {
		return err
	}
	if err := r.fs.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return dropEmptyParents(r.fs, path.Dir(p))
}

func dropEmptyParents(fs billy.Filesystem, dir string) error {
	for dir != "." && dir != "/" && dir != "" {
		entries, err := fs.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			dir = path.Dir(dir)
			continue
		}
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return nil
		}
		if err := fs.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		dir = path.Dir(dir)
	}
	return nil
}

func (r *Repo) write(w *git.Worktree, slug string, files scripthost.Files) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		p := slug + "/" + name
		if err := r.fs.MkdirAll(path.Dir(p), 0o700); err != nil {
			return err
		}
		f, err := r.fs.Create(p)
		if err != nil {
			return err
		}
		_, werr := io.WriteString(f, files[name])
		cerr := f.Close()
		if werr != nil {
			return werr
		}
		if cerr != nil {
			return cerr
		}
		if _, err := w.Add(p); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) commitAll(w *git.Worktree, op, msg, author string) (string, error) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		msg = "Update"
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	if author == "" {
		author = "Owner"
	}
	h, err := w.Commit(msg, &git.CommitOptions{Author: &object.Signature{Name: author, Email: "skills@popcan.invalid", When: r.now()}})
	if errors.Is(err, git.ErrEmptyCommit) {
		c, herr := r.head()
		if herr != nil || c == nil {
			return "", ErrStorage
		}
		return c.Hash.String(), nil
	}
	if err != nil {
		return "", r.abort(op, err)
	}
	return h.String(), nil
}

func (r *Repo) Delete(slug, author string) (string, error) {
	if !ValidSlug(slug) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil || c == nil {
		return "", ErrNotFound
	}
	existing, err := r.filesAt(c, slug)
	if err != nil {
		return "", err
	}
	w, err := r.prepare("delete")
	if err != nil {
		return "", err
	}
	if err := r.removeFolder(w, slug, existing); err != nil {
		return "", r.abort("delete", err)
	}
	return r.commitAll(w, "delete", "Delete "+slug, author)
}

// removeFolder drops every file HEAD has under slug from the index, then the whole folder from
// the worktree, empty subfolders and stray files included.
func (r *Repo) removeFolder(w *git.Worktree, slug string, files scripthost.Files) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if _, err := w.Remove(slug + "/" + name); err != nil && !errors.Is(err, index.ErrEntryNotFound) {
			return err
		}
	}
	if err := util.RemoveAll(r.fs, slug); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (r *Repo) filesAt(c *object.Commit, slug string) (scripthost.Files, error) {
	if c == nil {
		return nil, ErrNotFound
	}
	t, err := c.Tree()
	if err != nil {
		return nil, ErrStorage
	}
	st, err := t.Tree(slug)
	if err != nil {
		return nil, ErrNotFound
	}
	return filesOfTree(st)
}

func filesOfTree(st *object.Tree) (scripthost.Files, error) {
	out := scripthost.Files{}
	err := st.Files().ForEach(func(f *object.File) error {
		if len(out) >= MaxSkillFiles*2 || f.Size > MaxFileBytes {
			return ErrInvalid
		}
		s, err := f.Contents()
		if err != nil {
			return err
		}
		out[f.Name] = s
		return nil
	})
	if err != nil {
		return nil, ErrStorage
	}
	return out, nil
}

func (r *Repo) Files(slug, rev string) (scripthost.Files, string, error) {
	return r.FilesOf([]string{slug}, rev)
}

// FilesOf is Files for a skill that had other names: names[0] is the current one, the rest are
// earlier ones, and the first name the commit has is read.
func (r *Repo) FilesOf(names []string, rev string) (scripthost.Files, string, error) {
	if len(names) == 0 || slices.ContainsFunc(names, func(n string) bool { return !ValidSlug(n) }) {
		return nil, "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.commit(rev)
	if err != nil {
		return nil, "", err
	}
	for _, slug := range names {
		files, err := r.filesAt(c, slug)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		tree, err := r.treeHash(c, slug)
		return files, tree, err
	}
	return nil, "", ErrNotFound
}

func (r *Repo) treeHash(c *object.Commit, slug string) (string, error) {
	t, err := c.Tree()
	if err != nil {
		return "", ErrStorage
	}
	e, err := t.FindEntry(slug)
	if err != nil {
		return "", ErrNotFound
	}
	return e.Hash.String(), nil
}

func (r *Repo) Slugs() ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil || c == nil {
		return []string{}, err
	}
	t, err := c.Tree()
	if err != nil {
		return nil, ErrStorage
	}
	out := []string{}
	for _, e := range t.Entries {
		if e.Mode.IsFile() || !ValidSlug(e.Name) {
			continue
		}
		out = append(out, e.Name)
	}
	slices.Sort(out)
	return out, nil
}

func (r *Repo) History(slug string, limit int) ([]Commit, error) {
	return r.HistoryOf([]string{slug}, limit)
}

// HistoryOf is History across a skill's names: the commits that changed any of its folders.
func (r *Repo) HistoryOf(names []string, limit int) ([]Commit, error) {
	if len(names) == 0 || slices.ContainsFunc(names, func(n string) bool { return !ValidSlug(n) }) {
		return nil, ErrInvalid
	}
	if limit <= 0 || limit > MaxHistory {
		limit = 50
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, err := r.head(); err != nil || c == nil {
		return []Commit{}, err
	}
	it, err := r.r.Log(&git.LogOptions{PathFilter: func(p string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(p, n+"/") })
	}})
	if err != nil {
		return nil, ErrStorage
	}
	defer it.Close()
	out := []Commit{}
	for len(out) < limit {
		c, err := it.Next()
		if err != nil {
			break
		}
		out = append(out, Commit{Hash: c.Hash.String(), Message: strings.TrimSpace(c.Message), Author: c.Author.Name, At: c.Author.When.Unix()})
	}
	return out, nil
}

func (r *Repo) Diff(slug, rev string) ([]FileDiff, error) {
	return r.DiffOf([]string{slug}, rev)
}

// DiffOf is Diff across a skill's names: the folder the commit has against the one its parent
// has, so the commit that renamed the skill shows only what changed in its files.
func (r *Repo) DiffOf(names []string, rev string) ([]FileDiff, error) {
	if len(names) == 0 || slices.ContainsFunc(names, func(n string) bool { return !ValidSlug(n) }) {
		return nil, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.commit(rev)
	if err != nil {
		return nil, err
	}
	to, err := skillTree(c, names)
	if err != nil {
		return nil, err
	}
	from := &object.Tree{}
	if c.NumParents() > 0 {
		p, err := c.Parent(0)
		if err != nil {
			return nil, ErrStorage
		}
		if from, err = skillTree(p, names); err != nil {
			return nil, err
		}
	}
	changes, err := object.DiffTree(from, to)
	if err != nil {
		return nil, ErrStorage
	}
	out := []FileDiff{}
	for _, ch := range changes {
		rel := ch.To.Name
		if rel == "" {
			rel = ch.From.Name
		}
		p, err := ch.Patch()
		if err != nil {
			return nil, ErrStorage
		}
		status := "modified"
		switch {
		case ch.From.Name == "":
			status = "added"
		case ch.To.Name == "":
			status = "deleted"
		}
		text := p.String()
		if len(text) > 256<<10 {
			text = text[:256<<10]
		}
		out = append(out, FileDiff{Path: rel, Status: status, Patch: text})
	}
	slices.SortFunc(out, func(a, b FileDiff) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// LastWith is the newest commit whose tree has the folder slug.
func (r *Repo) LastWith(slug string) (string, error) {
	if !ValidSlug(slug) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, err := r.head(); err != nil || c == nil {
		return "", ErrNotFound
	}
	it, err := r.r.Log(&git.LogOptions{PathFilter: func(p string) bool { return strings.HasPrefix(p, slug+"/") }})
	if err != nil {
		return "", ErrStorage
	}
	defer it.Close()
	for {
		c, err := it.Next()
		if err != nil {
			return "", ErrNotFound
		}
		if t, err := c.Tree(); err == nil {
			if _, err := t.Tree(slug); err == nil {
				return c.Hash.String(), nil
			}
		}
	}
}

// skillTree is the folder of the first of names that c has, or an empty tree.
func skillTree(c *object.Commit, names []string) (*object.Tree, error) {
	t, err := c.Tree()
	if err != nil {
		return nil, ErrStorage
	}
	for _, n := range names {
		if st, err := t.Tree(n); err == nil {
			return st, nil
		}
	}
	return &object.Tree{}, nil
}

// Move renames a skill's folder in one commit; files are its contents under the new name.
func (r *Repo) Move(old, new string, files scripthost.Files, msg, author string) (string, error) {
	if !ValidSlug(old) || !ValidSlug(new) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil || c == nil {
		return "", ErrNotFound
	}
	existing, err := r.filesAt(c, old)
	if err != nil {
		return "", err
	}
	w, err := r.prepare("move")
	if err != nil {
		return "", err
	}
	if err := r.removeFolder(w, old, existing); err != nil {
		return "", r.abort("move", err)
	}
	if err := r.write(w, new, files); err != nil {
		return "", r.abort("move", err)
	}
	return r.commitAll(w, "move", msg, author)
}

// MoveDraft moves an actor's draft of old to new, keeping its files, message and base.
func (r *Repo) MoveDraft(actor, old, new string) error {
	d, files, err := r.Draft(actor, old)
	if err != nil {
		return err
	}
	if _, err := r.SaveDraft(actor, new, d.Base, files, d.Message, d.Author); err != nil {
		return err
	}
	return r.DeleteDraft(actor, old)
}
