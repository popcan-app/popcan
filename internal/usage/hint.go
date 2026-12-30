package usage

import (
	"context"
	"time"

	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/store/db"
)

// HintSeen is the operation that says a hint was shown. It is no change, so the list of activity leaves it out.
const HintSeen = "usage-hint-seen"

const (
	HintEvery = 7 * 24 * time.Hour
	hintDays  = 7

	// A dear chat that was a small one: few requests and little written, so that a model for quick answers would do.
	hintMinCost     = 250_000
	hintMaxRequests = 10
	hintMaxOutput   = 8_000
	hintTimes       = 3
)

type UsageHint struct {
	Chat    string      `json:"chat"`
	Label   string      `json:"label" doc:"The title of the chat"`
	Model   string      `json:"model"`
	Name    string      `json:"name,omitempty"`
	Cost    int64       `json:"cost" doc:"What the chat cost in the last 7 days, in micro-dollars"`
	Instead UsageAdvice `json:"instead"`
	Would   int64       `json:"would" doc:"About what the same tokens would have cost with the other model"`
}

type UsageHintState struct {
	Hint *UsageHint `json:"hint,omitempty" doc:"Missing when there is nothing to say, when the owner turned hints off and for a week after one was seen"`
}

// Hint names the dearest small chat of the last 7 days that the model for quick answers would have done for much less.
// It looks at numbers alone and asks no model.
func (s *Service) Hint(ctx context.Context, locale string) (UsageHintState, error) {
	if s.cfg.Hints != nil && !s.cfg.Hints(ctx) {
		return UsageHintState{}, nil
	}
	now := s.now()
	seen, err := s.q.UsageHintSeen(ctx)
	if err != nil {
		return UsageHintState{}, ErrStorage
	}
	if since := now.Sub(time.Unix(seen, 0)); since >= 0 && since < HintEvery {
		return UsageHintState{}, nil
	}
	t := s.table(ctx)
	advice, err := s.advice(ctx, t, locale)
	if err != nil {
		return UsageHintState{}, err
	}
	quick := map[string]UsageAdvice{}
	for _, a := range advice {
		if a.For == bundle.ForQuick && !a.Plan {
			quick[a.Connection] = a
		}
	}
	if len(quick) == 0 {
		return UsageHintState{}, nil
	}
	rows, err := s.q.SumUsage(ctx, s.day(now.AddDate(0, 0, 1-hintDays)))
	if err != nil {
		return UsageHintState{}, ErrStorage
	}
	return UsageHintState{Hint: t.hint(rows, quick)}, nil
}

func (t table) hint(rows []db.SumUsageRow, quick map[string]UsageAdvice) *UsageHint {
	provider := map[string]string{}
	models := map[string]int{}
	for _, r := range rows {
		switch {
		case r.Kind == KindModel && r.Cost > 0:
			if _, ok := quick[r.Subject]; ok {
				provider[r.Model] = r.Subject
			}
		case r.Kind == KindChat:
			models[r.Subject]++
		}
	}
	var best *UsageHint
	for _, r := range rows {
		if r.Kind != KindChat || r.Label == "" || r.PlanTokens > 0 || models[r.Subject] != 1 || r.Requests < 1 ||
			r.Cost < hintMinCost || r.Requests > hintMaxRequests || r.Output > hintMaxOutput || best != nil && r.Cost <= best.Cost {
			continue
		}
		a, ok := quick[provider[r.Model]]
		if !ok {
			continue
		}
		used, _ := t.find(a.Connection, r.Model)
		other, ok := t.find(a.Connection, a.Model)
		if !ok || other.model.ID == used.model.ID {
			continue
		}
		rates := other.price.RatesFor((r.Input + r.Cached) / r.Requests)
		would := sum(bundle.Price{Rates: rates}, r.Input-r.Written, r.Output, r.Cached, r.Written, TTL1h)
		if would > r.Cost/hintTimes {
			continue
		}
		best = &UsageHint{Chat: r.Subject, Label: r.Label, Model: r.Model, Name: used.model.Name, Cost: r.Cost, Instead: a, Would: would}
	}
	return best
}

func (s *Service) SeeHint(ctx context.Context) error {
	if err := s.q.SeeUsageHint(ctx, s.now().Unix()); err != nil {
		return ErrStorage
	}
	return nil
}
