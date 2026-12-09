package skills

import (
	"errors"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func validTreeHash(h string) bool {
	return len(h) == 40 && strings.Trim(h, "0123456789abcdef") == ""
}

func (r *Repo) TreeFiles(tree string) (scripthost.Files, error) {
	if !validTreeHash(tree) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t, err := r.r.TreeObject(plumbing.NewHash(tree))
	if err != nil {
		return nil, ErrNotFound
	}
	return filesOfTree(t)
}

func (r *Repo) Since(slug, tree string) ([]Commit, error) {
	if !ValidSlug(slug) {
		return nil, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, err := r.head(); err != nil || c == nil {
		return []Commit{}, err
	}
	it, err := r.r.Log(&git.LogOptions{PathFilter: func(p string) bool { return strings.HasPrefix(p, slug+"/") }})
	if err != nil {
		return nil, ErrStorage
	}
	defer it.Close()
	out := []Commit{}
	for len(out) < MaxHistory {
		c, err := it.Next()
		if err != nil {
			break
		}
		th, err := r.treeHash(c, slug)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if tree != "" && th == tree {
			break
		}
		out = append(out, Commit{Hash: c.Hash.String(), Message: strings.TrimSpace(c.Message), Author: c.Author.Name, At: c.Author.When.Unix()})
	}
	return out, nil
}
