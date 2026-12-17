package skills

import (
	"strings"

	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func validTreeHash(h string) bool {
	return len(h) == 40 && strings.Trim(h, "0123456789abcdef") == ""
}

// TreeFiles are the files of a version, those of shared/ it loads included.
func (r *Repo) TreeFiles(version string) (scripthost.Files, error) {
	if !validTreeHash(version) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.versionFiles(version)
}

// Since lists the commits that changed what a skill runs after it had the version.
func (r *Repo) Since(slug, version string) ([]Commit, error) {
	if !ValidSlug(slug) {
		return nil, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Commit{}
	err := r.walk([]string{slug}, func(c *object.Commit, now, _ string) bool {
		if version != "" && now == version {
			return false
		}
		out = append(out, commitView(c))
		return len(out) < MaxHistory
	})
	return out, err
}
