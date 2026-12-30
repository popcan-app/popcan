package usage

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/api"
)

const (
	OriginOwn       = "own"
	OriginPublished = "published"
	OriginBuiltin   = "builtin"
)

// UsageRates are micro-dollars per million tokens. A price of the cache that is missing is unknown and counts as the one of input.
type UsageRates struct {
	Input        int64  `json:"input"`
	Output       int64  `json:"output"`
	CacheRead    *int64 `json:"cacheRead,omitempty"`
	CacheWrite   *int64 `json:"cacheWrite,omitempty"`
	CacheWrite1h *int64 `json:"cacheWrite1h,omitempty"`
}

type UsageTier struct {
	Above int64      `json:"above" doc:"A request with more input tokens than this costs these rates as a whole"`
	Rates UsageRates `json:"rates"`
}

type UsageModel struct {
	Model   string      `json:"model"`
	Name    string      `json:"name,omitempty"`
	Maker   string      `json:"maker,omitempty"`
	Aliases []string    `json:"aliases"`
	Context int64       `json:"context,omitempty" doc:"Tokens that fit"`
	Can     []string    `json:"can" enum:"audio,images,pdf,thinking,tools,vectors"`
	Levels  []string    `json:"levels" enum:"none,minimal,low,medium,high,xhigh,max" doc:"Levels of thinking"`
	Retired bool        `json:"retired"`
	Origin  string      `json:"origin" enum:"own,published,builtin" doc:"Whose price holds: the owner's, that of popcan.app or the one Popcan came with"`
	From    string      `json:"from,omitempty" doc:"The UTC day since when the price holds"`
	Rates   UsageRates  `json:"rates"`
	Tiers   []UsageTier `json:"tiers"`
}

type UsageSource struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	License   string `json:"license"`
	Copyright string `json:"copyright"`
	Notice    string `json:"notice"`
}

type UsageModels struct {
	Items     []UsageModel  `json:"items"`
	Sources   []UsageSource `json:"sources" doc:"Where the published prices come from; empty without them"`
	ChangedAt int64         `json:"changedAt,omitempty" doc:"When popcan.app last changed its list"`
	FetchedAt int64         `json:"fetchedAt,omitempty"`
	Invalid   bool          `json:"invalid" doc:"The owner's own list has an error and is left out"`
}

type UsageAdvice struct {
	For        string `json:"for" enum:"quick,everyday,hard,pictures,listen,speak"`
	Connection string `json:"connection" enum:"anthropic,openai,gemini,claude,codex,copilot,antigravity"`
	Model      string `json:"model" doc:"What this connection is given"`
	Name       string `json:"name,omitempty"`
	Level      string `json:"level,omitempty" enum:"none,minimal,low,medium,high,xhigh,max"`
	Why        string `json:"why"`
	Cost       *int64 `json:"cost,omitempty" doc:"What a usual task costs, in micro-dollars; missing when it is not known"`
	Plan       bool   `json:"plan" doc:"The connection has a plan, so the cost is what it is worth"`
	CheckedOn  string `json:"checkedOn"`
	Old        bool   `json:"old" doc:"Nobody has checked this for more than 60 days"`
}

type UsageAdviceList struct {
	Items []UsageAdvice `json:"items" doc:"In the order of popcan.app: the first for pictures, listen and speak is the best"`
}

// Models are all models with a price, each with the one that holds now.
func (s *Service) Models(ctx context.Context) (UsageModels, error) {
	t := s.table(ctx)
	out := UsageModels{Items: []UsageModel{}, Sources: []UsageSource{}, FetchedAt: t.fetchedAt, Invalid: t.invalid}
	if len(t.published.List) > 0 {
		out.ChangedAt = t.published.ChangedAt.Unix()
	}
	for _, src := range t.published.Sources {
		out.Sources = append(out.Sources, UsageSource{Name: src.Name, URL: src.URL, License: src.License, Copyright: src.Copyright, Notice: src.Notice})
	}
	for _, p := range t.all() {
		m := UsageModel{
			Model: p.model.ID, Name: p.model.Name, Maker: p.model.Maker, Aliases: some(p.model.Aliases), Context: p.model.Context,
			Can: some(p.model.Can), Levels: some(p.model.Levels), Retired: p.model.Retired, Origin: p.origin, From: p.price.From,
			Rates: rates(p.price.Rates), Tiers: []UsageTier{},
		}
		for _, tier := range p.price.Tiers {
			m.Tiers = append(m.Tiers, UsageTier{Above: tier.Above, Rates: rates(tier.Rates)})
		}
		out.Items = append(out.Items, m)
	}
	return out, nil
}

func some(list []string) []string { return append([]string{}, list...) }

func rates(r bundle.Rates) UsageRates {
	return UsageRates{Input: r.Input, Output: r.Output, CacheRead: r.CacheRead, CacheWrite: r.CacheWrite, CacheWrite1h: r.CacheWrite1h}
}

func registerModels(s *api.Server, svc *Service) {
	op := func(id, path, summary string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: http.MethodGet, Path: path, Summary: summary, Tags: []string{"Usage"}}, "usage.read")
	}
	api.Register(s, op("usage-models", "/api/v1/usage/models", "Models with the price that holds now, where it comes from and since when"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body UsageModels }, error) {
			out, err := svc.Models(ctx)
			if err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{ Body UsageModels }{Body: out}, nil
		})
	api.Register(s, op("usage-advice", "/api/v1/usage/advice", "Which model popcan.app recommends for what, by kind of connection"),
		func(ctx context.Context, in *struct {
			Locale string `query:"locale" maxLength:"35"`
		},
		) (*struct{ Body UsageAdviceList }, error) {
			out, err := svc.Advice(ctx, in.Locale)
			if err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{ Body UsageAdviceList }{Body: out}, nil
		})
	owner := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary + " (owner only)", Tags: []string{"Usage"}}
	}
	api.Register(s, owner("usage-hint", http.MethodGet, "/api/v1/usage/hint", "A dear chat that a cheaper model would have done, at most once a week"),
		func(ctx context.Context, in *struct {
			Locale string `query:"locale" maxLength:"35"`
		},
		) (*struct{ Body UsageHintState }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			out, err := svc.Hint(ctx, in.Locale)
			if err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{ Body UsageHintState }{Body: out}, nil
		})
	api.Register(s, owner(HintSeen, http.MethodPost, "/api/v1/usage/hint/seen", "Note that the hint was shown, so that the next comes in a week at the earliest"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.SeeHint(ctx); err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{}{}, nil
		})
}
