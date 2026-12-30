package usage

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/link/locales"
)

const adviceFresh = 60 * 24 * time.Hour

// plans are the connections that pay for a plan and not for tokens.
var plans = []string{bundle.ConnectionClaude, bundle.ConnectionCodex, bundle.ConnectionCopilot, bundle.ConnectionAntigravity}

// Advice is what popcan.app recommends for the connections the owner has. The reasons are in a locale, else in English.
func (s *Service) Advice(ctx context.Context, locale string) (UsageAdviceList, error) {
	items, err := s.advice(ctx, s.table(ctx), locale)
	return UsageAdviceList{Items: items}, err
}

func (s *Service) advice(ctx context.Context, t table, locale string) ([]UsageAdvice, error) {
	out := []UsageAdvice{}
	if s.cfg.Advice == nil {
		return out, nil
	}
	lines := s.cfg.Advice(ctx)
	if len(lines) == 0 {
		return out, nil
	}
	conns, err := s.q.ListAgentConnections(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	has := map[string]bool{}
	for _, c := range conns {
		has[c.Provider] = true
	}
	for _, a := range lines {
		if !has[a.Connection] {
			continue
		}
		name := a.Model
		if a.Ref != "" {
			name = a.Ref
		}
		p, known := t.find(a.Connection, name)
		if p.model.Retired {
			continue
		}
		why, _ := locales.Pick(a.Why, locale, func(s string) bool { return s != "" })
		item := UsageAdvice{
			For: a.For, Connection: a.Connection, Model: a.Model, Name: p.model.Name, Level: a.Level, Why: why,
			Plan: slices.Contains(plans, a.Connection), CheckedOn: a.CheckedOn, Old: old(a.CheckedOn, t.now),
		}
		if a.Task != nil && known {
			cost := sum(p.price, a.Task.Input-a.Task.CacheRead, a.Task.Output, a.Task.CacheRead, 0, "")
			item.Cost = &cost
		}
		out = append(out, item)
	}
	return out, nil
}

func old(day string, now time.Time) bool {
	at, err := time.Parse(time.DateOnly, day)
	today := now.UTC().Truncate(24 * time.Hour)
	return err != nil || today.Sub(at) > adviceFresh
}
