package skills

import (
	"context"
	"errors"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const MaxReviewFileBytes = 256 << 10

var ErrNoApproval = errors.New("skills: no approved version")

type ReviewCommit struct {
	Commit
	AuthorKind string `json:"authorKind" enum:"agent,person"`
}

type ReviewFile struct {
	Path      string `json:"path"`
	Status    string `json:"status" enum:"added,modified,deleted"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Truncated bool   `json:"truncated"`
}

type ReviewSet struct {
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Unchanged []string `json:"unchanged"`
}

type SkillReview struct {
	Slug             string         `json:"slug"`
	TreeHash         string         `json:"treeHash"`
	ApprovedTree     string         `json:"approvedTree"`
	ApprovedAt       int64          `json:"approvedAt,omitempty"`
	PendingFunctions []string       `json:"pendingFunctions"`
	Commits          []ReviewCommit `json:"commits"`
	Files            []ReviewFile   `json:"files"`
	Needs            ReviewSet      `json:"needs"`
	Hosts            ReviewSet      `json:"hosts"`
}

func AuthorKind(author string) string {
	if author == "Owner" {
		return "person"
	}
	return "agent"
}

func compareSets(before, after []string) ReviewSet {
	before, after = sortedSet(before), sortedSet(after)
	set := ReviewSet{Added: minus(after, before), Removed: minus(before, after), Unchanged: []string{}}
	for _, x := range after {
		if slices.Contains(before, x) {
			set.Unchanged = append(set.Unchanged, x)
		}
	}
	return set
}

func capText(s string) (string, bool) {
	if len(s) <= MaxReviewFileBytes {
		return s, false
	}
	cut := MaxReviewFileBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func diffFiles(before, after scripthost.Files) []ReviewFile {
	paths := slices.Sorted(maps.Keys(before))
	for p := range after {
		if _, ok := before[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	out := []ReviewFile{}
	for _, p := range paths {
		b, inBefore := before[p]
		a, inAfter := after[p]
		if inBefore && inAfter && a == b {
			continue
		}
		f := ReviewFile{Path: p, Status: "modified"}
		switch {
		case !inBefore:
			f.Status = "added"
		case !inAfter:
			f.Status = "deleted"
		}
		var tb, ta bool
		f.Before, tb = capText(b)
		f.After, ta = capText(a)
		f.Truncated = tb || ta
		out = append(out, f)
	}
	return out
}

func (s *Service) approvedTree(ctx context.Context, slug string) (tree string, at int64, needs, hosts []string, err error) {
	approvals, err := s.q.ListSkillApprovals(ctx, slug)
	if err != nil {
		return "", 0, nil, nil, ErrStorage
	}
	needs, hosts = []string{}, []string{}
	for _, a := range approvals {
		if a.ApprovedAt > at || a.ApprovedAt == at && tree == "" {
			tree, at = a.TreeHash, a.ApprovedAt
		}
		needs = append(needs, decodeList(a.Needs)...)
		hosts = append(hosts, decodeList(a.Hosts)...)
	}
	return tree, at, sortedSet(needs), sortedSet(hosts), nil
}

func (s *Service) Review(ctx context.Context, slug string) (SkillReview, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return SkillReview{}, err
	}
	tree, at, approvedNeeds, approvedHosts, err := s.approvedTree(ctx, slug)
	if err != nil {
		return SkillReview{}, err
	}
	rv := SkillReview{Slug: slug, TreeHash: sk.TreeHash, ApprovedTree: tree, ApprovedAt: at, PendingFunctions: []string{}, Commits: []ReviewCommit{}}
	needs := []string{}
	for _, f := range sk.Functions {
		needs = append(needs, f.Needs...)
		if f.Status == StatusPending {
			rv.PendingFunctions = append(rv.PendingFunctions, f.Name)
		}
	}
	rv.Needs = compareSets(approvedNeeds, needs)
	rv.Hosts = compareSets(approvedHosts, sk.Meta.Hosts)
	after, err := s.repo.TreeFiles(sk.TreeHash)
	if err != nil {
		return SkillReview{}, err
	}
	before := scripthost.Files{}
	if tree != "" {
		if before, err = s.repo.TreeFiles(tree); err != nil {
			before = scripthost.Files{}
		}
	}
	rv.Files = diffFiles(before, after)
	commits, err := s.repo.Since(slug, tree)
	if err != nil {
		return SkillReview{}, err
	}
	for _, c := range commits {
		rv.Commits = append(rv.Commits, ReviewCommit{Commit: c, AuthorKind: AuthorKind(c.Author)})
	}
	return rv, nil
}

func (s *Service) Reject(ctx context.Context, slug, treeHash, author string) (Skill, error) {
	if _, err := s.Get(ctx, slug); err != nil {
		return Skill{}, err
	}
	tree, _, _, _, err := s.approvedTree(ctx, slug)
	if err != nil {
		return Skill{}, err
	}
	if tree == "" {
		return Skill{}, ErrNoApproval
	}
	files, err := s.repo.TreeFiles(tree)
	if err != nil {
		return Skill{}, ErrNoApproval
	}
	meta, fns, err := s.Check(ctx, files)
	if err != nil {
		return Skill{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.shown(ctx, slug, treeHash); err != nil {
		return Skill{}, err
	}
	if now, _, _, _, err := s.approvedTree(ctx, slug); err != nil || now != tree {
		return Skill{}, ErrChanged
	}
	return s.store(ctx, slug, files, meta, fns, "Reject changes since the approved version "+tree[:7], author)
}
