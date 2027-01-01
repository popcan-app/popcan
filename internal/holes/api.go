package holes

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type HoleThingInput struct {
	Kind string `json:"kind" minLength:"1" maxLength:"32"`
	ID   string `json:"id" minLength:"1" maxLength:"200"`
}

type HoleTask struct {
	Chat string `json:"chat" doc:"The agent's chat that works on it"`
}

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("nothing like that is installed")
	case errors.Is(err, ErrOff):
		return api.Coded(http.StatusConflict, "off", "the check for known vulnerabilities is off")
	case errors.Is(err, ErrNothing):
		return api.Coded(http.StatusConflict, "nothing", "no change of its code fixes a known vulnerability")
	case errors.Is(err, ErrNoAgent):
		return api.Coded(http.StatusConflict, "no-agent", "no agent can take this now; check the agent and its model in Settings")
	case errors.Is(err, ErrLater):
		return api.Coded(http.StatusConflict, "busy", "somebody works on it now; try again later")
	}
	return api.Err(err)
}

func op(id, method, path, summary string) huma.Operation {
	return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Holes"}}
}

// Register adds the operations. All of them are for the owner's session alone.
func Register(s *api.Server, svc *Service) {
	api.Register(s, op("holes-get", http.MethodGet, "/api/v1/holes", "Known security holes in the packages of Popcan, skills, services, widgets and pages (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body HolesReport }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			r, err := svc.Report(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body HolesReport }{Body: r}, nil
		})
	look := op("holes-look", http.MethodPost, "/api/v1/holes/look", "Compare everything with the public database again soon (owner only)")
	look.DefaultStatus = http.StatusAccepted
	api.Register(s, look, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		if err := api.OwnerOnly(ctx); err != nil {
			return nil, err
		}
		return &struct{}{}, apiErr(svc.Look(ctx))
	})
	api.Register(s, op("holes-put-away", http.MethodPost, "/api/v1/holes/put-away", "Put the notice of one thing away until it has a new hole that deserves one (owner only)"),
		func(ctx context.Context, in *struct{ Body HoleThingInput }) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.PutAway(ctx, in.Body.Kind, in.Body.ID))
		})
	api.Register(s, op("holes-give", http.MethodPost, "/api/v1/holes/give", "Have an agent close the known holes of a skill, a service, a widget or a page (owner only)"),
		func(ctx context.Context, in *struct{ Body HoleThingInput }) (*struct{ Body HoleTask }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			chat, err := svc.Give(ctx, in.Body.Kind, in.Body.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body HoleTask }{Body: HoleTask{Chat: chat}}, nil
		})
}
