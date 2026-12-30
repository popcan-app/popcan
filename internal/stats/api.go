package stats

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// Opened is the operation that says which section was opened. It is no change, so the list of activity leaves it out.
const Opened = "stats-opened"

type StatsSwitch struct {
	On bool `json:"on"`
}

type StatsOpened struct {
	Section string `json:"section" enum:"home,inbox,phone,apps,files,network,backups,mail,calls,contacts,calendar,pages,wallet,vault,data,agentdata,browsersessions,tasks,skills,usage,settings,achievements,news,hosting,support"`
	Wide    bool   `json:"wide" doc:"The window is wider than one column"`
}

type statusOut struct{ Body StatsStatus }

func fail(err error) error {
	switch {
	case errors.Is(err, ErrNoID):
		return api.Coded(http.StatusConflict, "no-id", "this server has no popcan.app ID")
	case errors.Is(err, ErrOff):
		return api.Coded(http.StatusConflict, "off", "popcan.app is switched off")
	case errors.Is(err, ErrMerged):
		return api.Coded(http.StatusConflict, "merged", "this popcan.app ID was merged into another, which holds the statistics now")
	case errors.Is(err, ErrGone):
		return huma.Error503ServiceUnavailable("the statistics cannot be read on this server")
	}
	return api.Err(err)
}

// Register adds the operations. All are the owner's session alone; recent is for deleting.
func Register(s *api.Server, svc *Service, recent func(context.Context) error) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary + " (owner only)", Tags: []string{"popcan.app"}}
	}
	status := func(ctx context.Context) (*statusOut, error) {
		st, err := svc.Status(ctx)
		if err != nil {
			return nil, fail(err)
		}
		return &statusOut{Body: st}, nil
	}
	api.Register(s, op("stats-get", http.MethodGet, "/api/v1/stats", "Whether Popcan sends statistics to popcan.app"),
		func(ctx context.Context, _ *struct{}) (*statusOut, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return status(ctx)
		})
	api.Register(s, op("stats-switch", http.MethodPut, "/api/v1/stats", "Turn statistics on or off; what was sent stays"),
		func(ctx context.Context, in *struct{ Body StatsSwitch }) (*statusOut, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.Switch(ctx, in.Body.On); err != nil {
				return nil, fail(err)
			}
			return status(ctx)
		})
	api.Register(s, op("stats-sent", http.MethodGet, "/api/v1/stats/sent", "The last batches, letter for letter"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body StatsSent }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			sent, err := svc.Sent(ctx)
			if err != nil {
				return nil, fail(err)
			}
			return &struct{ Body StatsSent }{Body: sent}, nil
		})
	api.Register(s, op("stats-erase", http.MethodPost, "/api/v1/stats/erase", "Ask popcan.app to delete what was sent, with the rewards it brought"),
		func(ctx context.Context, _ *struct{}) (*statusOut, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.Erase(ctx); err != nil {
				return nil, fail(err)
			}
			return status(ctx)
		})
	api.Register(s, op(Opened, http.MethodPost, "/api/v1/stats/opened", "Note that a section was opened today"),
		func(ctx context.Context, in *struct{ Body StatsOpened }) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			svc.Opened(in.Body.Section, in.Body.Wide)
			return &struct{}{}, nil
		})
}
