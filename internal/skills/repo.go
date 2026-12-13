package skills

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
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
	return &Repo{r: r, fs: w.Filesystem, now: now}, nil
}

func MemoryRepo(now func() time.Time) *Repo {
	fs := memfs.New()
	r, _ := git.Init(memory.NewStorage(), fs)
	return &Repo{r: r, fs: fs, now: now}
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
	w, err := r.r.Worktree()
	if err != nil {
		return "", ErrStorage
	}
	if err := r.fs.MkdirAll(slug, 0o700); err != nil {
		return "", ErrStorage
	}
	var existing scripthost.Files
	if c, _ := r.head(); c != nil {
		existing, _ = r.filesAt(c, slug)
	}
	for name := range existing {
		if _, keep := files[name]; !keep {
			if _, err := w.Remove(slug + "/" + name); err != nil {
				return "", ErrStorage
			}
		}
	}
	names := slices.Sorted(maps.Keys(files))
	for _, name := range names {
		p := slug + "/" + name
		f, err := r.fs.Create(p)
		if err != nil {
			return "", ErrStorage
		}
		_, werr := io.WriteString(f, files[name])
		cerr := f.Close()
		if werr != nil || cerr != nil {
			return "", ErrStorage
		}
		if _, err := w.Add(p); err != nil {
			return "", ErrStorage
		}
	}
	return r.commitAll(w, msg, author)
}

func (r *Repo) commitAll(w *git.Worktree, msg, author string) (string, error) {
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
		return "", ErrStorage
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
	w, err := r.r.Worktree()
	if err != nil {
		return "", ErrStorage
	}
	for name := range existing {
		if _, err := w.Remove(slug + "/" + name); err != nil {
			return "", ErrStorage
		}
	}
	return r.commitAll(w, "Delete "+slug, author)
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
	w, err := r.r.Worktree()
	if err != nil {
		return "", ErrStorage
	}
	for name := range existing {
		if _, err := w.Remove(old + "/" + name); err != nil {
			return "", ErrStorage
		}
	}
	if err := r.fs.MkdirAll(new, 0o700); err != nil {
		return "", ErrStorage
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		p := new + "/" + name
		if dir := path.Dir(p); dir != new {
			if err := r.fs.MkdirAll(dir, 0o700); err != nil {
				return "", ErrStorage
			}
		}
		f, err := r.fs.Create(p)
		if err != nil {
			return "", ErrStorage
		}
		_, werr := io.WriteString(f, files[name])
		cerr := f.Close()
		if werr != nil || cerr != nil {
			return "", ErrStorage
		}
		if _, err := w.Add(p); err != nil {
			return "", ErrStorage
		}
	}
	return r.commitAll(w, msg, author)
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
