package setup

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/api"
)

type progressOut struct{ Body Progress }

func Register(s *api.Server, svc *Service) {
	s.PrefixSchemas(reflect.TypeFor[Progress]().PkgPath(), "Setup")
	answer := func(ctx context.Context) (*progressOut, error) {
		p, err := svc.Progress(ctx)
		if err != nil {
			return nil, api.Err(err)
		}
		return &progressOut{Body: p}, nil
	}
	api.Register(s, huma.Operation{OperationID: "setup-progress", Method: http.MethodGet, Path: "/api/v1/setup", Summary: "Which steps of the first setup are open, and why the phone is not up (owner only)", Tags: []string{"Setup"}},
		func(ctx context.Context, _ *struct{}) (*progressOut, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			return answer(ctx)
		})
	api.Register(s, huma.Operation{OperationID: "setup-step", Method: http.MethodPut, Path: "/api/v1/setup/steps/{step}", Summary: "Note that the owner has answered a step of the setup (owner only)", Description: "It changes nothing else: what the step chose is stored by the operations for it. A step with a text stays open until agreements-decide has the owner's word for the version in force.", Tags: []string{"Setup"}},
		func(ctx context.Context, in *struct {
			Step Step `path:"step" enum:"languages,access,services,backups,agent,allow,stash"`
			Body struct {
				Answer string `json:"answer,omitempty" enum:"anthropic,openai,gemini,compatible,app,none" doc:"Only for the step agent, which needs it"`
			}
		},
		) (*progressOut, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			if err := svc.Leave(ctx, in.Step, in.Body.Answer); err != nil {
				if errors.Is(err, ErrInvalid) {
					return nil, huma.Error422UnprocessableEntity(err.Error())
				}
				return nil, api.Err(err)
			}
			return answer(ctx)
		})
}
