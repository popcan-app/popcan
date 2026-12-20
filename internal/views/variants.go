package views

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// MaxVariants is how many sets of params one page is kept drawn with, besides none.
const MaxVariants = 16

type pageKey struct{ skill, name string }

// WantPage asks for a page drawn with params it was never drawn with. Nothing waits for it: the next pass draws it,
// and the page's readers hear of it as of any page drawn again. It answers false when the page cannot take more.
func (s *Service) WantPage(ctx context.Context, slug, name, query string) bool {
	if query == "" {
		return true
	}
	k := pageKey{slug, name}
	s.mu.Lock()
	if s.wanted == nil {
		s.wanted = map[pageKey]map[string]bool{}
	}
	if s.wanted[k][query] {
		s.mu.Unlock()
		return true
	}
	if len(s.wanted[k]) >= MaxVariants {
		s.mu.Unlock()
		return false
	}
	s.mu.Unlock()
	rows, err := s.Q.ListSkillViews(ctx, slug)
	if err != nil {
		return false
	}
	have := 0
	for _, r := range rows {
		if r.Name == name && r.Size != "" {
			have++
		}
	}
	if have >= MaxVariants {
		return false
	}
	s.mu.Lock()
	if s.wanted[k] == nil {
		s.wanted[k] = map[string]bool{}
	}
	s.wanted[k][query] = true
	s.mu.Unlock()
	s.Touch(slug)
	return true
}

// Variant answers whether a page's params are ones it takes, as the query its rows are kept under.
func Variant(sk skills.Skill, f skills.Function, query string) bool {
	if query == "" {
		return true
	}
	if f.View == nil || f.View.Kind != scripthost.ViewPage || len(f.View.Params) == 0 {
		return false
	}
	l, err := widgetdef.ParseLink("open:page:" + sk.Slug + "/" + f.Route() + "?" + query)
	return err == nil && l.Query() == query && widgetdef.CheckParams(f.View.Params, l) == nil
}

// variants splits a page into one view for each set of params it is drawn with: none, those it was drawn with and
// still takes, and those asked for, up to MaxVariants. The rows of params it no longer takes are given back to drop.
func (s *Service) variants(sk skills.Skill, v view) ([]view, []db.RenderedView) {
	bySize := map[string][]db.RenderedView{}
	for _, r := range v.rows {
		bySize[r.Size] = append(bySize[r.Size], r)
	}
	k := pageKey{sk.Slug, v.Name}
	s.mu.Lock()
	asked := slices.Sorted(func(yield func(string) bool) {
		for q := range s.wanted[k] {
			if !yield(q) {
				return
			}
		}
	})
	s.mu.Unlock()
	keep := []string{""}
	for _, q := range append(sortedKeys(bySize), asked...) {
		if q != "" && !slices.Contains(keep, q) && len(keep) <= MaxVariants && Variant(sk, v.Function, q) {
			keep = append(keep, q)
		}
	}
	s.mu.Lock()
	for q := range s.wanted[k] {
		if _, drawn := bySize[q]; drawn || !slices.Contains(keep, q) {
			delete(s.wanted[k], q)
		}
	}
	if len(s.wanted[k]) == 0 {
		delete(s.wanted, k)
	}
	s.mu.Unlock()
	var stale []db.RenderedView
	for _, size := range sortedKeys(bySize) {
		if !slices.Contains(keep, size) {
			stale = append(stale, bySize[size]...)
		}
	}
	out := make([]view, 0, len(keep))
	for _, q := range keep {
		pv := v
		pv.variant, pv.rows = q, bySize[q]
		out = append(out, pv)
	}
	return out, stale
}

func (s *Service) dropVariants(ctx context.Context, rows []db.RenderedView) error {
	for _, r := range rows {
		if err := s.Q.DropRenderedSize(ctx, db.DropRenderedSizeParams{Skill: r.Skill, Name: r.Name, Size: r.Size}); err != nil {
			return err
		}
	}
	if len(rows) > 0 {
		s.Changed()
	}
	return nil
}

// params is what a page drawn for a variant gets.
func (v view) params() map[string]string {
	if v.variant == "" {
		return nil
	}
	l, err := widgetdef.ParseLink("open:page:x/x?" + v.variant)
	if err != nil {
		return nil
	}
	return l.Values()
}
