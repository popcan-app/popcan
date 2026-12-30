package sources

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	packName   = "pack"
	objectName = "objects"
	listName   = "packs.json"

	maxPacks    = 2000
	maxFiles    = 256
	maxFolders  = 256
	maxDepth    = 16
	maxPackSize = 4 << 20
	maxTree     = 1 << 20
	maxList     = 256 << 10
)

// entry is one pack of a copy. Tree tells whether its folder changed since the last look.
type entry struct {
	Tree     string             `json:"tree"`
	Header   packfile.Header    `json:"header"`
	Digest   string             `json:"digest"`
	SeenAt   int64              `json:"seenAt"`
	Problems []packfile.Problem `json:"problems,omitempty"`
	// Late are problems of the version, not of the files.
	Late []packfile.Problem `json:"late,omitempty"`
}

func (e entry) usable() bool { return len(e.Problems) == 0 && len(e.Late) == 0 }

type shelf struct {
	Reader string `json:"reader"`
	// Root says that the whole repository is one pack.
	Root    bool    `json:"root,omitempty"`
	Entries []entry `json:"entries"`

	folder string
}

func (s *shelf) find(id string) (entry, bool) {
	if s == nil {
		return entry{}, false
	}
	i := slices.IndexFunc(s.Entries, func(e entry) bool { return e.Header.ID == id })
	if i < 0 {
		return entry{}, false
	}
	return s.Entries[i], true
}

func (s *shelf) packs() int {
	n := 0
	for _, e := range s.Entries {
		if e.usable() {
			n++
		}
	}
	return n
}

// download stores what arrives and names it. Nothing of it is believed before index is through.
func download(ctx context.Context, from io.ReadCloser, folder string, l limits) (*pile, func(), error) {
	defer func() { _ = from.Close() }()
	f, err := os.OpenFile(filepath.Join(folder, packName), os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, err
	}
	done := func() { _ = f.Close() }
	n, err := io.Copy(f, io.LimitReader(from, l.wire+1))
	if err == nil && n > l.wire {
		err = ErrTooBig
	}
	var p *pile
	if err == nil {
		p, err = newPile(f, l)
	}
	if err == nil {
		err = p.index(ctx)
	}
	if err == nil {
		err = p.save(filepath.Join(folder, objectName))
	}
	if err != nil {
		done()
		return nil, nil, err
	}
	return p, done, nil
}

func openPile(folder string, l limits) (*pile, func(), error) {
	f, err := os.Open(filepath.Join(folder, packName))
	if err != nil {
		return nil, nil, err
	}
	p, err := newPile(f, l)
	if err == nil {
		err = p.load(filepath.Join(folder, objectName))
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return p, func() { _ = f.Close() }, nil
}

// errFolder is a folder git itself would not make. It refuses its pack alone.
var errFolder = errors.New("sources: this folder cannot be read")

func (p *pile) tree(h plumbing.Hash) ([]gitpack.Entry, error) {
	b, err := p.read(h, plumbing.TreeObject, maxTree)
	if errors.Is(err, ErrTooBig) {
		return nil, errFolder
	}
	if err != nil {
		return nil, err
	}
	t, err := gitpack.ParseTree(b)
	if err != nil {
		return nil, errFolder
	}
	return t, nil
}

func (p *pile) root(commit plumbing.Hash) (plumbing.Hash, []gitpack.Entry, error) {
	b, err := p.read(commit, plumbing.CommitObject, gitpack.MaxCommit)
	if err != nil {
		return plumbing.ZeroHash, nil, err
	}
	c, err := gitpack.ParseCommit(b)
	if err != nil {
		return plumbing.ZeroHash, nil, errDamaged
	}
	t, err := p.tree(c.Tree)
	return c.Tree, t, err
}

func named(t []gitpack.Entry, name string) (gitpack.Entry, bool) {
	i := slices.IndexFunc(t, func(e gitpack.Entry) bool { return e.Name == name })
	if i < 0 {
		return gitpack.Entry{}, false
	}
	return t[i], true
}

var packParts = []string{packfile.File, "README.md", "icon.webp", "test.json", packfile.FilesFolder, packfile.TakesFolder}

// parts are those entries of a repository that belong to the one pack it is.
func parts(t []gitpack.Entry) []gitpack.Entry {
	return slices.DeleteFunc(slices.Clone(t), func(e gitpack.Entry) bool { return !slices.Contains(packParts, e.Name) })
}

func refuse(file, code, text string) []packfile.Problem {
	return []packfile.Problem{{File: textcap.Line(file, 200), Code: code, Text: text}}
}

// files reads one folder. Whatever is not a plain file of a fair size refuses the pack, and nothing else.
func (p *pile) files(t []gitpack.Entry) (map[string][]byte, []packfile.Problem, error) {
	type folder struct {
		at    string
		depth int
		list  []gitpack.Entry
	}
	out := map[string][]byte{}
	var total int64
	folders := 1
	for todo := []folder{{list: t}}; len(todo) > 0; {
		d := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, e := range d.list {
			path := d.at + e.Name
			if !plain(e.Name) {
				return nil, refuse(path, "name", "This name cannot be used. Rename the file."), nil
			}
			switch e.Mode {
			case filemode.Symlink:
				return nil, refuse(path, "link", "Links are not allowed. Put the file itself here."), nil
			case filemode.Submodule:
				return nil, refuse(path, "submodule", "Submodules are not allowed. Put the files themselves here."), nil
			case filemode.Dir:
				if folders++; folders > maxFolders || d.depth >= maxDepth {
					return nil, refuse(path, "too-many", "There are too many folders."), nil
				}
				sub, err := p.tree(e.Hash)
				if errors.Is(err, errFolder) {
					return nil, oddFolder(path), nil
				}
				if err != nil {
					return nil, nil, err
				}
				todo = append(todo, folder{path + "/", d.depth + 1, sub})
				continue
			}
			size, ok := p.size(e.Hash, plumbing.BlobObject)
			if !ok {
				return nil, nil, errDamaged
			}
			if len(out) >= maxFiles {
				return nil, refuse(path, "too-many", "A pack may have 256 files."), nil
			}
			if total += size; total > maxPackSize {
				return nil, refuse(path, "too-big", "A pack may have 4 MiB."), nil
			}
			b, err := p.read(e.Hash, plumbing.BlobObject, maxPackSize)
			if err != nil {
				return nil, nil, err
			}
			out[path] = slices.Clone(b)
		}
	}
	return out, nil, nil
}

func oddFolder(path string) []packfile.Problem {
	return refuse(path, "folder", "This folder cannot be read. Commit it again with git.")
}

func plain(name string) bool {
	return !strings.ContainsAny(name, `\:`) && textcap.Line(name, 200) == name
}

func (s *Service) entryOf(p *pile, id string, hash plumbing.Hash, t []gitpack.Entry, community bool) (entry, error) {
	e := entry{Tree: hash.String()}
	files, bad, err := p.files(t)
	if err != nil {
		return e, err
	}
	if bad == nil {
		e.Header, e.Digest, bad = s.header(id, files, community)
	}
	e.Header.ID, e.Problems = id, bad
	return e, nil
}

func (s *Service) header(id string, files map[string][]byte, community bool) (packfile.Header, string, []packfile.Problem) {
	pack, bad := s.o.read(id, files, community)
	if len(bad) == 0 && pack.Digest == "" {
		bad = refuse(packfile.File, "digest", "This pack cannot be read.")
	}
	return pack.Header, pack.Digest, bad
}

// survey lists the packs of a commit and reads again only what changed.
func (s *Service) survey(ctx context.Context, p *pile, commit plumbing.Hash, a address, community bool, before *shelf) (*shelf, error) {
	hash, top, err := p.root(commit)
	if err != nil {
		return nil, err
	}
	out := &shelf{Reader: s.o.Version}
	known := map[string]entry{}
	if before != nil && before.Reader == out.Reader {
		for _, e := range before.Entries {
			if e.Tree != "" {
				known[e.Header.ID] = e
			}
		}
	}
	add := func(id string, hash plumbing.Hash, t func() ([]gitpack.Entry, error)) error {
		e, ok := known[id]
		if !ok || e.Tree != hash.String() {
			list, err := t()
			switch {
			case errors.Is(err, errFolder):
				e = entry{Tree: hash.String(), Header: packfile.Header{ID: id}, Problems: oddFolder(id)}
			case err != nil:
				return err
			default:
				if e, err = s.entryOf(p, id, hash, list, community); err != nil {
					return err
				}
			}
		}
		e.Late, e.SeenAt = nil, 0
		out.Entries = append(out.Entries, e)
		return nil
	}
	folder, ok := named(top, packfile.Folder)
	if !ok || folder.Mode != filemode.Dir {
		f, ok := named(top, packfile.File)
		if !ok || f.Mode == filemode.Dir {
			return nil, ErrNoPacks
		}
		out.Root = true
		list := parts(top)
		id, err := s.rootID(p, f, list, a)
		if err != nil {
			return nil, err
		}
		return out, add(id, hash, func() ([]gitpack.Entry, error) { return list, nil })
	}
	list, err := p.tree(folder.Hash)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Mode != filemode.Dir {
			continue
		}
		if len(out.Entries) >= maxPacks {
			return nil, ErrTooBig
		}
		if !goodID(e.Name) {
			h := packfile.Header{ID: textcap.Line(e.Name, 64)}
			out.Entries = append(out.Entries, entry{Header: h, Problems: refuse(packfile.Folder+"/"+e.Name, "name", "The folder of a pack has small letters, digits and dashes.")})
			continue
		}
		if err := add(e.Name, e.Hash, func() ([]gitpack.Entry, error) { return p.tree(e.Hash) }); err != nil {
			return nil, err
		}
	}
	if len(out.Entries) == 0 {
		return nil, ErrNoPacks
	}
	return out, nil
}

func goodID(s string) bool {
	return s != "" && len(s) <= workspace.MaxSlug && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && s[0] != '-' && s[len(s)-1] != '-'
}

// rootID names a pack without a folder of its own by its app, else by its repository.
func (s *Service) rootID(p *pile, f gitpack.Entry, list []gitpack.Entry, a address) (string, error) {
	b, err := p.read(f.Hash, plumbing.BlobObject, maxPackSize)
	if err != nil && !errors.Is(err, ErrTooBig) {
		return "", err
	}
	id := ""
	if h, _ := s.o.parse("", b); h.App != nil {
		id = workspace.AppSlug(h.App.Package)
	} else if files, ok := named(list, packfile.FilesFolder); ok && files.Mode == filemode.Dir {
		if t, err := p.tree(files.Hash); err != nil {
			return "", err
		} else if server, ok := named(t, "server"); ok && server.Mode == filemode.Dir {
			if t, err = p.tree(server.Hash); err != nil {
				return "", err
			}
			if len(t) == 1 {
				id = t[0].Name
			}
		}
	}
	if !goodID(id) {
		id = strings.Trim(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return '-'
		}, strings.ToLower(filepath.Base(a.repository()))), "-")
	}
	if !goodID(id) {
		id = "pack"
	}
	return id, nil
}

func (s *shelf) save(folder string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, listName), b, 0o600)
}

func loadShelf(folder string) (*shelf, error) {
	b, err := os.ReadFile(filepath.Join(folder, listName))
	if err != nil {
		return nil, err
	}
	s := &shelf{folder: folder}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	return s, nil
}
