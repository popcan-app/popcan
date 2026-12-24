package skills

import (
	"context"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// OnReach hears whether a host a run asked answered: ok false is a transient failure.
func (s *Service) OnReach(f func(host string, ok bool)) { s.reach.Store(&f) }

func (s *Service) reached(host string, ok bool) {
	if f := s.reach.Load(); f != nil {
		(*f)(host, ok)
	}
}

// TitleFixes names the commit of what the caller applies from its draft until Untitle.
func (s *Service) TitleFixes(c Caller, title string) {
	s.titles.Store(ActorOf(c), textcap.Line(strings.ReplaceAll(title, "\n", " "), 120))
}

func (s *Service) Untitle(c Caller) { s.titles.Delete(ActorOf(c)) }

func (s *Service) titled(actor, msg string) string {
	if t, ok := s.titles.Load(actor); ok {
		return t.(string)
	}
	return msg
}

// FixApplied finds the change that made tree the version of slug on main, as long as it is applied, and its patch.
func (s *Service) FixApplied(ctx context.Context, slug, tree string) (SkillApply, []FileDiff, bool) {
	rows, err := s.q.ListSkillApplies(ctx, db.ListSkillAppliesParams{Slug: slug, Lim: 20})
	if err != nil {
		return SkillApply{}, nil, false
	}
	for _, r := range rows {
		if r.Kind != ApplySelf || r.Status != ApplyApplied {
			continue
		}
		from, to := treesOf(r, slug)
		if to == "" || to != tree {
			continue
		}
		var diff []FileDiff
		if from != "" {
			diff, _ = s.repo.DiffTrees(from, to)
		}
		return applyOf(r), diff, true
	}
	return SkillApply{}, nil, false
}

// treesOf are the versions of slug before and after a change, empty when it is not in it.
func treesOf(r db.SkillApply, slug string) (from, to string) {
	ch, ok, _ := changesIn(r)
	if !ok {
		if r.Slug != slug {
			return "", ""
		}
		return r.FromTree, r.ToTree
	}
	for _, m := range ch.Modules {
		if m.Slug == slug {
			from, to = m.From, m.To
		}
	}
	return from, to
}

// FixReasons is what an owner should look at in the changes agents applied that led slug from one version to another.
func (s *Service) FixReasons(ctx context.Context, slug, from, to string) []string {
	rows, err := s.q.ListSkillApplies(ctx, db.ListSkillAppliesParams{Slug: slug, Lim: 20})
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range rows {
		if to == from {
			break
		}
		before, after := treesOf(r, slug)
		if r.Kind != ApplySelf || r.Status != ApplyApplied || after == "" || after != to {
			continue
		}
		for _, why := range decodeList(r.Reasons) {
			if !slices.Contains(out, why) {
				out = append(out, why)
			}
		}
		to = before
	}
	return out
}
