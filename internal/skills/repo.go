package skills

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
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
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	MaxSkillFiles = 64
	MaxSkillBytes = 2 << 20
	MaxFileBytes  = 512 << 10
	MaxHistory    = 200

	// MaxRepoFiles and MaxRepoBytes cap every file of the workspace together, MaxSharedFiles and
	// MaxSharedBytes those of shared/.
	MaxRepoFiles   = 8192
	MaxRepoBytes   = 64 << 20
	MaxSharedFiles = 256
	MaxSharedBytes = 4 << 20
)

// ErrMoved: main got another commit since the change was made ready.
var ErrMoved = errors.New("skills: main moved on")

type Repo struct {
	mu  sync.Mutex
	r   *git.Repository
	fs  billy.Filesystem
	now func() time.Time
	dir string
	log *slog.Logger
	// apps names the package of skills whose code does not say it as a literal.
	apps     map[string]string
	trees    map[plumbing.Hash]workspace.Tree
	versions map[[2]plumbing.Hash]string
	sizes    map[string]int64
	marks    map[string]bool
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
	return newRepo(r, w.Filesystem, now, dir), nil
}

func newRepo(r *git.Repository, fs billy.Filesystem, now func() time.Time, dir string) *Repo {
	return &Repo{
		r: r, fs: fs, now: now, dir: dir, log: slog.Default(), apps: map[string]string{},
		trees: map[plumbing.Hash]workspace.Tree{}, versions: map[[2]plumbing.Hash]string{}, sizes: map[string]int64{}, marks: map[string]bool{},
	}
}

func MemoryRepo(now func() time.Time) *Repo {
	fs := memfs.New()
	r, _ := git.Init(memory.NewStorage(), fs)
	return newRepo(r, fs, now, "")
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

func ValidSlug(s string) bool { return workspace.ValidSlug(s) }

// checkSize holds files to the limits of one skill. Files of shared/ a skill loads count against a
// second allowance of the same size.
func checkSize(files scripthost.Files) error {
	if len(files) == 0 || len(files) > MaxSkillFiles {
		return fmt.Errorf("%w: number of files", ErrInvalid)
	}
	total := 0
	for _, src := range files {
		if len(src) > MaxFileBytes {
			return fmt.Errorf("%w: file too large", ErrInvalid)
		}
		total += len(src)
	}
	if total > MaxSkillBytes {
		return fmt.Errorf("%w: skill too large", ErrInvalid)
	}
	return nil
}

// cleanName allows what scripthost does and the skill's own .agents/ folder.
func cleanName(name string) error {
	inner := strings.TrimPrefix(name, workspace.Agents+"/")
	if clean, err := scripthost.CleanPath(inner); err != nil || clean != inner {
		return fmt.Errorf("%w: file name", ErrInvalid)
	}
	if inner != name {
		if err := workspace.CheckModulePath(name); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	return nil
}

func CheckFiles(files scripthost.Files) error {
	own, shared := splitShared(files)
	if err := checkSize(own); err != nil {
		return err
	}
	for name := range own {
		if err := cleanName(name); err != nil {
			return err
		}
	}
	if len(shared) > 0 {
		if err := checkSize(shared); err != nil {
			return fmt.Errorf("%w (files it loads from shared/)", err)
		}
	}
	_, skill := own[workspace.Entry]
	_, module := own[workspace.WidgetEntry]
	if !skill && !module {
		return fmt.Errorf("%w: index.ts missing (index.tsx for a widget module)", ErrInvalid)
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

// commitTree puts the tree want on main as one commit and makes the worktree follow. When the
// worktree cannot, main goes back to where it was and nothing has changed.
func (r *Repo) commitTree(op string, want plumbing.Hash, msg, author string) (string, error) {
	if !r.indexWritable() {
		r.log.Warn("skills: index not writable, rebuilding it from HEAD", "op", op)
		if err := r.restore(); err != nil {
			return "", err
		}
	}
	old, err := r.head()
	if err != nil {
		return "", err
	}
	if old != nil && old.TreeHash == want {
		return old.Hash.String(), nil
	}
	msg = strings.TrimSpace(msg)
	if msg == "" {
		msg = "Update"
	}
	if author == "" {
		author = "Owner"
	}
	var parents []plumbing.Hash
	if old != nil {
		parents = []plumbing.Hash{old.Hash}
	}
	sig := object.Signature{Name: author, Email: "skills@popcan.invalid", When: r.now()}
	h, err := r.writeObject(&object.Commit{Author: sig, Committer: sig, Message: truncate(msg, 200), TreeHash: want, ParentHashes: parents}, plumbing.CommitObject)
	if err != nil {
		return "", r.fail(op, err)
	}
	ref, err := r.r.Reference(plumbing.HEAD, false)
	if err != nil {
		return "", r.fail(op, err)
	}
	name := ref.Name()
	if ref.Type() == plumbing.SymbolicReference {
		name = ref.Target()
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(name, h)); err != nil {
		return "", r.fail(op, err)
	}
	if err := r.restore(); err == nil {
		return h.String(), nil
	}
	if old != nil {
		err = r.r.Storer.SetReference(plumbing.NewHashReference(name, old.Hash))
	} else {
		err = r.r.Storer.RemoveReference(name)
	}
	if err != nil {
		return "", r.fail(op, err)
	}
	if rerr := r.restore(); rerr != nil {
		r.log.Error("skills: restoring the worktree failed", "op", op)
	}
	return "", ErrStorage
}

// main is HEAD's tree; before the first commit it has only the .gitignore. A repository from before the workspace is
// laid out as one first.
func (r *Repo) main() (workspace.Tree, error) {
	c, err := r.head()
	if err != nil {
		return nil, err
	}
	if c == nil {
		b, err := r.putBlob(workspace.IgnoreText)
		return workspace.Tree{workspace.Ignore: b}, err
	}
	if legacy, err := r.legacy(c); err != nil {
		return nil, err
	} else if legacy {
		if err := r.layout(c); err != nil {
			return nil, err
		}
		if c, err = r.head(); err != nil {
			return nil, err
		}
	}
	return r.tree(c.TreeHash)
}

// change commits main with edit applied to it.
func (r *Repo) change(op, msg, author string, edit func(t workspace.Tree) error) (string, error) {
	main, err := r.main()
	if err != nil {
		return "", err
	}
	next := maps.Clone(main)
	if err := edit(next); err != nil {
		return "", err
	}
	if err := r.checkLimits(main, next); err != nil {
		return "", err
	}
	want, err := r.writeTree(next)
	if err != nil {
		return "", err
	}
	return r.commitTree(op, want, msg, author)
}

// guessDir is the folder of a skill: widgets/ for a widget module, services/ for a service, the app's when the code (or a hint) names the app the skill is
// called after, else the one it has, else browser/ for a skill that uses web and workflows/.
func (r *Repo) guessDir(t workspace.Tree, slug string, files scripthost.Files) string {
	if isModule(files) {
		return workspace.Module{Kind: workspace.Widget, Name: slug, Slug: slug}.Dir()
	}
	if isService(files) {
		return workspace.Module{Kind: workspace.Service, Name: slug, Slug: slug}.Dir()
	}
	for _, pkg := range append(appLiterals(files), r.apps[slug]) {
		if workspace.ValidPackage(pkg) && workspace.AppSlug(pkg) == slug {
			return workspace.AppModule(pkg).Dir()
		}
	}
	if dir, ok := dirOf(t, slug); ok && !strings.HasPrefix(dir, workspace.Widgets+"/") && !strings.HasPrefix(dir, workspace.Services+"/") {
		return dir
	}
	kind := workspace.Workflow
	for p, src := range files {
		if isCode(p) && webNeed.MatchString(src) {
			kind = workspace.Browser
		}
	}
	return workspace.Module{Kind: kind, Name: slug, Slug: slug}.Dir()
}

var (
	appLiteral = regexp.MustCompile("(?:\\bapp[\"']?[ \t]*:[ \t\r\n]*[\"'`]|[\"'`]apps:)([A-Za-z0-9_.]{3,255})[\"'`]")
	webNeed    = regexp.MustCompile(`\bneeds[ \t]*:[ \t\r\n]*\[[^\]]*["']web["']`)
)

func appLiterals(files scripthost.Files) []string {
	var out []string
	for p, src := range files {
		if !isCode(p) || isTest(p) {
			continue
		}
		for _, m := range appLiteral.FindAllStringSubmatch(src, -1) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

// SetApp tells the repository which app a skill is named after.
func (r *Repo) SetApp(slug, pkg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pkg != "" {
		r.apps[slug] = pkg
	}
}

// put replaces the folder of slug with files, in the folder it belongs to now.
func (r *Repo) put(t workspace.Tree, slug string, files scripthost.Files) error {
	dir := r.guessDir(t, slug, files)
	drop(t, slug)
	for name, src := range files {
		b, err := r.putBlob(src)
		if err != nil {
			return err
		}
		t[dir+"/"+name] = b
	}
	return nil
}

func drop(t workspace.Tree, slug string) {
	for _, dir := range t.Folders(slug) {
		maps.DeleteFunc(t, func(p string, _ workspace.Blob) bool { return strings.HasPrefix(p, dir+"/") })
	}
}

func (r *Repo) Save(slug string, files scripthost.Files, msg, author string) (string, error) {
	if !ValidSlug(slug) {
		return "", ErrInvalid
	}
	if err := ownFiles(files); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.change("save", msg, author, func(t workspace.Tree) error { return r.put(t, slug, files) })
}

func (r *Repo) Delete(slug, author string) (string, error) {
	if !ValidSlug(slug) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.change("delete", "Delete "+slug, author, func(t workspace.Tree) error {
		if _, ok := dirOf(t, slug); !ok {
			return ErrNotFound
		}
		drop(t, slug)
		delete(r.apps, slug)
		return nil
	})
}

// Move renames a skill's folder in one commit; files are its contents under the new name.
func (r *Repo) Move(old, new string, files scripthost.Files, msg, author string) (string, error) {
	if !ValidSlug(old) || !ValidSlug(new) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.change("move", msg, author, func(t workspace.Tree) error {
		if _, ok := dirOf(t, old); !ok {
			return ErrNotFound
		}
		drop(t, old)
		return r.put(t, new, files)
	})
}

// ownFiles is CheckFiles for files a caller sends: the ones of shared/ are never among them.
func ownFiles(files scripthost.Files) error {
	if _, shared := splitShared(files); len(shared) > 0 {
		return fmt.Errorf("%w: file name", ErrInvalid)
	}
	return CheckFiles(files)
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

// Files are the skill's own files at a revision (main when empty) and its version. The version
// also covers the files of shared/ the skill loads; Code has those too.
func (r *Repo) Files(slug, rev string) (scripthost.Files, string, error) {
	return r.FilesOf([]string{slug}, rev)
}

// Code is everything a run of the skill may load: its own files and, under ../../shared/, those of
// shared/ they reach.
func (r *Repo) Code(slug, rev string) (scripthost.Files, string, error) {
	if !ValidSlug(slug) {
		return nil, "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.commit(rev)
	if err != nil {
		return nil, "", err
	}
	v, err := r.version(c.TreeHash, slug)
	if err != nil {
		return nil, "", err
	}
	files, err := r.versionFiles(v)
	return files, v, err
}

// FilesOf is Files for a skill that had other names: names[0] is the current one, the rest are
// earlier ones, and the first name the commit has is read.
func (r *Repo) FilesOf(names []string, rev string) (scripthost.Files, string, error) {
	if !validNames(names) {
		return nil, "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.commit(rev)
	if err != nil {
		return nil, "", err
	}
	v, err := r.versionOf(c.TreeHash, names)
	if err != nil {
		return nil, "", err
	}
	if v == "" {
		return nil, "", ErrNotFound
	}
	files, err := r.versionFiles(v)
	own, _ := splitShared(files)
	return own, v, err
}

func validNames(names []string) bool {
	return len(names) > 0 && !slices.ContainsFunc(names, func(n string) bool { return !ValidSlug(n) })
}

func (r *Repo) Slugs() ([]string, error) {
	mods, err := r.Modules()
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		out = append(out, m.Slug)
	}
	return out, err
}

// Modules lists the skills on main with their folders, by slug.
func (r *Repo) Modules() ([]workspace.Module, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil || c == nil {
		return nil, err
	}
	t, err := r.tree(c.TreeHash)
	if err != nil {
		return nil, err
	}
	return r.modulesOf(t)
}

func (r *Repo) History(slug string, limit int) ([]Commit, error) {
	return r.HistoryOf([]string{slug}, limit)
}

// walk calls f, newest first, with every commit that changed the version the first of names has.
func (r *Repo) walk(names []string, f func(c *object.Commit, version, before string) bool) error {
	head, err := r.head()
	if err != nil || head == nil {
		return err
	}
	it, err := r.r.Log(&git.LogOptions{})
	if err != nil {
		return ErrStorage
	}
	defer it.Close()
	known := map[plumbing.Hash]string{}
	at := func(c *object.Commit) (string, error) {
		if v, ok := known[c.Hash]; ok {
			return v, nil
		}
		v, err := r.versionOf(c.TreeHash, names)
		known[c.Hash] = v
		return v, err
	}
	for {
		c, err := it.Next()
		if err != nil {
			return nil
		}
		now, err := at(c)
		if err != nil {
			return err
		}
		before := ""
		if c.NumParents() > 0 {
			p, err := c.Parent(0)
			if err != nil {
				return ErrStorage
			}
			if before, err = at(p); err != nil {
				return err
			}
		}
		delete(known, c.Hash)
		if now != before && !f(c, now, before) {
			return nil
		}
	}
}

func commitView(c *object.Commit) Commit {
	return Commit{Hash: c.Hash.String(), Message: strings.TrimSpace(c.Message), Author: c.Author.Name, At: c.Author.When.Unix()}
}

// HistoryOf is History across a skill's names: the commits that changed what it runs.
func (r *Repo) HistoryOf(names []string, limit int) ([]Commit, error) {
	if !validNames(names) {
		return nil, ErrInvalid
	}
	if limit <= 0 || limit > MaxHistory {
		limit = 50
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Commit{}
	err := r.walk(names, func(c *object.Commit, _, _ string) bool {
		out = append(out, commitView(c))
		return len(out) < limit
	})
	return out, err
}

func (r *Repo) Diff(slug, rev string) ([]FileDiff, error) {
	return r.DiffOf([]string{slug}, rev)
}

// DiffOf is Diff across a skill's names: the version the commit has against the one its parent
// has, so the commit that renamed or moved the skill shows only what changed in its files.
func (r *Repo) DiffOf(names []string, rev string) ([]FileDiff, error) {
	if !validNames(names) {
		return nil, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.commit(rev)
	if err != nil {
		return nil, err
	}
	to, err := r.versionOf(c.TreeHash, names)
	if err != nil {
		return nil, err
	}
	from := ""
	if c.NumParents() > 0 {
		p, err := c.Parent(0)
		if err != nil {
			return nil, ErrStorage
		}
		if from, err = r.versionOf(p.TreeHash, names); err != nil {
			return nil, err
		}
	}
	return r.diffVersions(from, to)
}

// LastWith is the newest commit that has the skill slug.
func (r *Repo) LastWith(slug string) (string, error) {
	if !ValidSlug(slug) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	found := ""
	err := r.walk([]string{slug}, func(c *object.Commit, now, _ string) bool {
		if now != "" {
			found = c.Hash.String()
		} else if c.NumParents() > 0 {
			found = c.ParentHashes[0].String()
		}
		return found == ""
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", ErrNotFound
	}
	return found, nil
}

// Compose adds to a skill's own files the files of shared/ they load: main's, or the actor's draft's.
func (r *Repo) Compose(actor string, own scripthost.Files) (scripthost.Files, error) {
	if _, shared := splitShared(own); len(shared) > 0 {
		return nil, fmt.Errorf("%w: file name", ErrInvalid)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	main, err := r.main()
	if err != nil {
		return nil, err
	}
	if actor != "" {
		d, err := r.loadDraft(actor)
		if err != nil {
			return nil, err
		}
		main = d.merged
	}
	used, err := r.sharedBy(own, main.Under(workspace.Shared))
	if err != nil || len(used) == 0 {
		return own, err
	}
	out := maps.Clone(own)
	for p, src := range used {
		out[workspace.SharedUp+p] = src
	}
	return out, nil
}

// ModuleOf is where a skill is on main.
func (r *Repo) ModuleOf(slug string) (workspace.Module, bool) {
	mods, err := r.Modules()
	i := slices.IndexFunc(mods, func(m workspace.Module) bool { return m.Slug == slug })
	if err != nil || i < 0 {
		return workspace.Module{}, false
	}
	return mods[i], true
}
