package skills

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

const MaxReviewBaselines = 8

var ErrNoApproval = errors.New("skills: no approved version")

type ReviewCommit struct {
	Commit
	AuthorKind string `json:"authorKind" enum:"agent,person"`
}

type ReviewFile struct {
	Path      string   `json:"path"`
	Status    string   `json:"status" enum:"added,modified,deleted"`
	Before    string   `json:"before" doc:"The whole file as last approved for these functions; empty when they were never approved"`
	After     string   `json:"after" doc:"The whole file under review"`
	Functions []string `json:"functions" doc:"The pending functions this difference is for"`
}

type ReviewSet struct {
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Unchanged []string `json:"unchanged"`
}

type ReviewFunction struct {
	Name       string    `json:"name"`
	ApprovedAt int64     `json:"approvedAt,omitempty" doc:"When this function was last approved; missing when never"`
	Needs      ReviewSet `json:"needs"`
	Hosts      ReviewSet `json:"hosts"`
}

type ReviewReject struct {
	TreeHash    string   `json:"treeHash"`
	ApprovedAt  int64    `json:"approvedAt"`
	Approved    []string `json:"approved" doc:"Functions that are approved in that version"`
	NotApproved []string `json:"notApproved" doc:"Functions of the current version that are missing or not approved in that version"`
}

type Shown struct {
	TreeHash   string `json:"treeHash" minLength:"40" maxLength:"40" doc:"Tree hash of the version under review"`
	ReviewHash string `json:"reviewHash" minLength:"64" maxLength:"64" doc:"Changes with the version, the waiting functions and what each was last approved with"`
}

type SkillReview struct {
	Slug string `json:"slug"`
	Shown
	Problems  []CodeProblem    `json:"problems" doc:"Hidden characters in the code; nothing can be approved while there are any"`
	Functions []ReviewFunction `json:"functions" doc:"The functions waiting for approval, each against its own last approval"`
	Commits   []ReviewCommit   `json:"commits"`
	Files     []ReviewFile     `json:"files"`
	Needs     ReviewSet        `json:"needs" doc:"Over all functions; added when any function asks for what it was not granted itself"`
	Hosts     ReviewSet        `json:"hosts"`
	Declared  ReviewSet        `json:"declared" doc:"What stash.ts, network.ts, media.ts and backup.ts declare, in plain words, against what is in force"`
	Missed    []string         `json:"missed" doc:"The declared things the phone's device image cannot do yet"`
	Origin    *PackOrigin      `json:"origin,omitempty" doc:"The pack the skill came with; missing when it is the owner's own"`
	Reject    *ReviewReject    `json:"reject,omitempty" doc:"The version a reject returns to; missing when there is none"`
}

func AuthorKind(author string) string {
	if author == "Owner" {
		return "person"
	}
	return "agent"
}

func compareSets(before, after []string) ReviewSet {
	before, after = sortedSet(before), sortedSet(after)
	added := minus(after, before)
	return ReviewSet{Added: added, Removed: minus(before, after), Unchanged: minus(after, added)}
}

func mergeSets(sets []ReviewSet) ReviewSet {
	var added, removed, unchanged []string
	for _, s := range sets {
		added = append(added, s.Added...)
		removed = append(removed, s.Removed...)
		unchanged = append(unchanged, s.Unchanged...)
	}
	added = sortedSet(added)
	unchanged = minus(sortedSet(unchanged), added)
	return ReviewSet{Added: added, Removed: minus(minus(sortedSet(removed), added), unchanged), Unchanged: unchanged}
}

type baseline struct {
	tree      string
	at        int64
	files     scripthost.Files
	functions []string
}

func (b baseline) missing() bool { return b.files == nil }

func diffBaselines(bases []baseline, after scripthost.Files) []ReviewFile {
	out := []ReviewFile{}
	paths := slices.Collect(maps.Keys(after))
	for _, b := range bases {
		paths = slices.AppendSeq(paths, maps.Keys(b.files))
	}
	for _, p := range sortedSet(paths) {
		a, inAfter := after[p]
		first := len(out)
		for _, b := range bases {
			was, inBefore := b.files[p]
			if inBefore == inAfter && was == a {
				continue
			}
			status := "modified"
			switch {
			case !inBefore:
				status = "added"
			case !inAfter:
				status = "deleted"
			}
			if i := slices.IndexFunc(out[first:], func(f ReviewFile) bool { return f.Status == status && f.Before == was }); i >= 0 {
				f := &out[first+i]
				f.Functions = sortedSet(append(f.Functions, b.functions...))
				continue
			}
			out = append(out, ReviewFile{Path: p, Status: status, Before: was, After: a, Functions: sortedSet(b.functions)})
		}
		slices.SortFunc(out[first:], func(x, y ReviewFile) int { return slices.Compare(x.Functions, y.Functions) })
	}
	return out
}

func approvalOf(approvals []db.SkillApproval, name string) (db.SkillApproval, bool) {
	i := slices.IndexFunc(approvals, func(a db.SkillApproval) bool { return a.Name == name })
	if i < 0 {
		return db.SkillApproval{}, false
	}
	return approvals[i], true
}

func shownOf(sk Skill, approvals []db.SkillApproval) Shown {
	waiting := []db.SkillApproval{}
	for _, f := range sk.Functions {
		if f.Status == StatusPending {
			a, _ := approvalOf(approvals, f.Name)
			a.Name = f.Name
			waiting = append(waiting, a)
		}
	}
	b, _ := json.Marshal([]any{sk.Slug, sk.TreeHash, waiting})
	sum := sha256.Sum256(b)
	return Shown{TreeHash: sk.TreeHash, ReviewHash: hex.EncodeToString(sum[:])}
}

func (s *Service) baselines(sk Skill, approvals []db.SkillApproval) []baseline {
	byTree := map[string]*baseline{}
	var whole baseline
	for _, f := range sk.Functions {
		if f.Status != StatusPending {
			continue
		}
		a, ok := approvalOf(approvals, f.Name)
		if !ok {
			whole.functions = append(whole.functions, f.Name)
			continue
		}
		b := byTree[a.TreeHash]
		if b == nil {
			b = &baseline{tree: a.TreeHash}
			byTree[a.TreeHash] = b
		}
		b.at = max(b.at, a.ApprovedAt)
		b.functions = append(b.functions, f.Name)
	}
	trees := slices.SortedFunc(maps.Values(byTree), func(a, b *baseline) int {
		return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(len(b.functions), len(a.functions)), cmp.Compare(a.tree, b.tree))
	})
	out := []baseline{}
	for _, b := range trees {
		var err error
		if len(out) < MaxReviewBaselines {
			b.files, err = s.repo.TreeFiles(b.tree)
		}
		if b.missing() || err != nil {
			whole.functions = append(whole.functions, b.functions...)
			continue
		}
		out = append(out, *b)
	}
	if len(whole.functions) > 0 {
		out = append(out, whole)
	}
	return out
}

func rejectTo(sk Skill, approvals []db.SkillApproval, bases []baseline) *ReviewReject {
	if len(bases) == 0 || bases[0].missing() {
		return nil
	}
	r := &ReviewReject{TreeHash: bases[0].tree, ApprovedAt: bases[0].at, Approved: []string{}, NotApproved: []string{}}
	for _, a := range approvals {
		if a.TreeHash == r.TreeHash {
			r.Approved = append(r.Approved, a.Name)
		}
	}
	for _, f := range sk.Functions {
		if !slices.Contains(r.Approved, f.Name) {
			r.NotApproved = append(r.NotApproved, f.Name)
		}
	}
	return r
}

func (s *Service) pendingBaselines(ctx context.Context, slug string) (Skill, []db.SkillApproval, []baseline, error) {
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return Skill{}, nil, nil, err
	}
	approvals, err := s.q.ListSkillApprovals(ctx, slug)
	if err != nil {
		return Skill{}, nil, nil, ErrStorage
	}
	return sk, approvals, s.baselines(sk, approvals), nil
}

func (s *Service) Review(ctx context.Context, slug string) (SkillReview, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sk, approvals, bases, err := s.pendingBaselines(ctx, slug)
	if err != nil {
		return SkillReview{}, err
	}
	rv := SkillReview{Slug: slug, Shown: shownOf(sk, approvals), Problems: []CodeProblem{}, Functions: []ReviewFunction{}, Commits: []ReviewCommit{}, Reject: rejectTo(sk, approvals, bases)}
	var needs, hosts []ReviewSet
	for _, f := range sk.Functions {
		a, _ := approvalOf(approvals, f.Name)
		rf := ReviewFunction{Name: f.Name, ApprovedAt: a.ApprovedAt, Needs: compareSets(decodeList(a.Needs), f.Needs), Hosts: compareSets(decodeList(a.Hosts), sk.Meta.Hosts)}
		needs, hosts = append(needs, rf.Needs), append(hosts, rf.Hosts)
		if f.Status == StatusPending {
			rv.Functions = append(rv.Functions, rf)
		}
	}
	if len(sk.Functions) == 0 {
		hosts = append(hosts, compareSets(nil, sk.Meta.Hosts))
	}
	if o, ok := s.originOf(ctx, slug); ok {
		rv.Origin = &o
	}
	rv.Needs, rv.Hosts = mergeSets(needs), mergeSets(hosts)
	if err := s.reviewDeclared(ctx, &rv, sk.Meta); err != nil {
		return SkillReview{}, err
	}
	after, err := s.repo.TreeFiles(sk.TreeHash)
	if err != nil {
		return SkillReview{}, err
	}
	if he, ok := errors.AsType[*HiddenError](hiddenIn(after)); ok {
		rv.Problems = numbered(he.Problems)
	}
	rv.Files = diffBaselines(bases, after)
	var commits []Commit
	for _, b := range bases {
		since, err := s.repo.Since(slug, b.tree)
		if err != nil {
			return SkillReview{}, err
		}
		if len(since) > len(commits) {
			commits = since
		}
	}
	for _, c := range commits {
		rv.Commits = append(rv.Commits, ReviewCommit{Commit: c, AuthorKind: AuthorKind(c.Author)})
	}
	return rv, nil
}

// Reject puts the last approved version back, the files of shared/ it loads too. Other skills that
// load them wait for approval where that changes what they run.
func (s *Service) Reject(ctx context.Context, slug string, seen Shown, author string) (Skill, error) {
	target := func() (baseline, error) {
		_, _, bases, err := s.pendingBaselines(ctx, slug)
		if err != nil {
			return baseline{}, err
		}
		if len(bases) == 0 || bases[0].missing() {
			return baseline{}, ErrNoApproval
		}
		return bases[0], nil
	}
	var paths, slugs []string
	err := landing(func() error {
		s.mu.RLock()
		to, err := target()
		s.mu.RUnlock()
		if err != nil {
			return err
		}
		l, err := s.repo.RestoreLanding(slug, to.files)
		if err != nil {
			return err
		}
		return s.putBack(ctx, l, "Reject changes since the approved version "+to.tree[:7], author, func([]landedModule) error {
			if _, _, err := s.shown(ctx, slug, seen); err != nil {
				return err
			}
			if now, err := target(); err != nil || now.tree != to.tree {
				return ErrChanged
			}
			return nil
		}, func(mods []landedModule) error {
			paths, slugs = l.Paths, slugsOf(mods)
			return nil
		})
	})
	if err != nil {
		return Skill{}, err
	}
	s.outdate(ctx, slices.Clone(paths), slugs)
	return s.Get(ctx, slug)
}
