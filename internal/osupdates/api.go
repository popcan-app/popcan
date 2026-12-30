package osupdates

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/upkeep"
)

type SystemWhich struct {
	Machine string `json:"machine,omitempty" maxLength:"64" doc:"The id of the server; empty for the one Popcan runs on"`
}

// Register adds the operations. recent refuses anybody but the owner who signed in a moment ago.
func Register(s *api.Server, svc *Service, recent func(ctx context.Context) error) {
	op := func(id, method, at, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/system/updates" + at, Summary: summary, Tags: []string{"System updates"}}
	}
	api.Register(s, api.Scoped(op("system-updates", http.MethodGet, "", "What updates of Alpine and its kernel wait on each server, and which close known holes"), "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body SystemUpdates }, error) {
			v, err := svc.State(ctx)
			return &struct{ Body SystemUpdates }{Body: v}, apiErr(err)
		})
	api.Register(s, op("system-updates-check", http.MethodPost, "/check", "Ask Alpine now (owner session only)"),
		func(ctx context.Context, in *struct{ Body SystemWhich }) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return nil, apiErr(svc.Look(ctx, in.Body.Machine))
		})
	api.Register(s, op("system-updates-install", http.MethodPost, "/install", "Install what waits, except for a kernel; the phone goes on (owner session signed in recently)"),
		func(ctx context.Context, in *struct{ Body SystemWhich }) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return nil, apiErr(svc.Install(ctx, in.Body.Machine))
		})
	api.Register(s, op("system-machine-restart", http.MethodPost, "/restart", "Restart a server, with its new kernel when one waits (owner session signed in recently)"),
		func(ctx context.Context, in *struct {
			Body struct {
				SystemWhich
				When   string `json:"when" enum:"now,quiet,not" doc:"not takes back quiet, which waits until nobody uses the phone and no chat or run is going on, at most as long as service time lasts"`
				Anyway bool   `json:"anyway,omitempty" doc:"With now: cut off what is going on"`
			}
		},
		) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			switch in.Body.When {
			case "quiet":
				return nil, apiErr(svc.RestartQuiet(ctx, in.Body.Machine))
			case "not":
				return nil, apiErr(svc.RestartNot(ctx, in.Body.Machine))
			}
			return nil, apiErr(svc.Restart(ctx, in.Body.Machine, in.Body.Anyway))
		})
}

func apiErr(err error) error {
	for _, e := range []struct {
		is           error
		code, detail string
	}{
		{ErrNoRoot, "unavailable", "nothing on this server takes care of its updates; run setup.sh of a new version there"},
		{ErrAway, "away", "the server does not answer"},
		{ErrDoing, "doing", "the server is at it already"},
		{ErrBusy, "busy", "a backup or work on the phone or the apps is going on; try again when it is done"},
		{ErrUsed, "used", "somebody uses the phone, or a call, a chat or a skill is going on"},
		{ErrNothing, "nothing", "no update waits"},
		{upkeep.ErrBusy, "service-time", "service time is running; try again when it is done"},
	} {
		if errors.Is(err, e.is) {
			return api.Coded(http.StatusConflict, e.code, e.detail)
		}
	}
	if errors.Is(err, ErrNoMachine) {
		return huma.Error404NotFound("there is no such server")
	}
	return api.Err(err)
}
