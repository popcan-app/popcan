package usage

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

var ErrNotBuilt = errors.New("usage: not built yet")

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

func (s *Service) Models(context.Context) (UsageModels, error) { return UsageModels{}, ErrNotBuilt }

// Advice puts the reasons in a locale, else in English.
func (s *Service) Advice(context.Context, string) (UsageAdviceList, error) {
	return UsageAdviceList{}, ErrNotBuilt
}

func modelsErr(err error) error {
	if errors.Is(err, ErrNotBuilt) {
		return api.Coded(http.StatusNotImplemented, "not-built", "not built yet")
	}
	return api.Fail(err, "storage failure")
}

func registerModels(s *api.Server, svc *Service) {
	op := func(id, path, summary string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: http.MethodGet, Path: path, Summary: summary, Tags: []string{"Usage"}}, "usage.read")
	}
	api.Register(s, op("usage-models", "/api/v1/usage/models", "Models with the price that holds now, where it comes from and since when"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body UsageModels }, error) {
			out, err := svc.Models(ctx)
			if err != nil {
				return nil, modelsErr(err)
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
				return nil, modelsErr(err)
			}
			return &struct{ Body UsageAdviceList }{Body: out}, nil
		})
}
