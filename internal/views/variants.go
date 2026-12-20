package views

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const (
	// MaxVariants is how many sets of params one page is kept drawn with, besides none; the ones opened last stay.
	MaxVariants = 16
	// MaxAsks is how many sets of params a page was never drawn with may be asked for in an hour.
	MaxAsks = MaxVariants
	// VariantIdle is how long a set of params nobody opens is kept drawn.
	VariantIdle = 7 * 24 * time.Hour
	seenEvery   = time.Hour
)

type pageKey struct{ skill, name string }

// WantPage asks for a page drawn with params it was never drawn with. Nothing waits for it: the next pass draws it,
// and the page's readers hear of it as of any page drawn again. It answers false when too many new sets were asked for
// the page in the last hour.
func (s *Service) WantPage(ctx context.Context, slug, name, query string) bool {
	if query == "" {
		return true
	}
	k := pageKey{slug, name}
	now := s.Now()
	s.mu.Lock()
	if s.wanted == nil {
		s.wanted, s.asks = map[pageKey]map[string]time.Time{}, map[pageKey][]time.Time{}
	}
	if _, ok := s.wanted[k][query]; ok {
		s.mu.Unlock()
		return true
	}
	s.asks[k] = slices.DeleteFunc(s.asks[k], func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	if len(s.asks[k]) >= MaxAsks {
		s.mu.Unlock()
		return false
	}
	s.asks[k] = append(s.asks[k], now)
	if s.wanted[k] == nil {
		s.wanted[k] = map[string]time.Time{}
	}
	s.wanted[k][query] = now
	s.mu.Unlock()
	s.Touch(slug)
	return true
}

// SeenPageWith says that a page drawn with the params of query was opened, so that it stays drawn with them.
func (s *Service) SeenPageWith(ctx context.Context, slug, name, query string) {
	s.SeenPage(slug, name)
	if query == "" {
		return
	}
	now := s.Now()
	_ = s.Q.SeePageVariant(ctx, db.SeePageVariantParams{SeenAt: now.Unix(), Skill: slug, Name: name, Size: query, Before: now.Add(-seenEvery).Unix()})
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

// variants splits a page into one view for each set of params it is drawn with: none, and those it still takes that
// were asked for or opened in the last VariantIdle, the ones opened last first, up to MaxVariants. The rows of the others
// are given back to drop.
func (s *Service) variants(sk skills.Skill, v view) ([]view, []db.RenderedView) {
	bySize := map[string][]db.RenderedView{}
	for _, r := range v.rows {
		bySize[r.Size] = append(bySize[r.Size], r)
	}
	k := pageKey{sk.Slug, v.Name}
	now := s.Now()
	used := map[string]time.Time{}
	for q, rows := range bySize {
		if q != "" {
			used[q] = time.Unix(rows[0].SeenAt, 0)
		}
	}
	s.mu.Lock()
	for q, at := range s.wanted[k] {
		if at.After(used[q]) {
			used[q] = at
		}
	}
	s.mu.Unlock()
	var list []string
	for q, at := range used {
		if now.Sub(at) < VariantIdle && Variant(sk, v.Function, q) {
			list = append(list, q)
		}
	}
	slices.SortFunc(list, func(a, b string) int {
		if c := used[b].Compare(used[a]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	keep := append([]string{""}, list[:min(len(list), MaxVariants)]...)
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
