package models

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/api"
)

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ai.ErrInvalid), errors.Is(err, ai.ErrAssignment):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return api.Fail(err, "storage failure")
}

func ownerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner can change which model does what")
	}
	return nil
}

type roleOut struct{ Body ModelRole }

func Register(s *api.Server, r *Router) {
	tags := []string{"Agent"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "model-roles", Method: http.MethodGet, Path: "/api/v1/models/roles", Summary: "Which model does which kind of work, and where the data of each goes", Tags: tags}, "agent.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ModelRole }, error) {
			l, err := r.Roles(ctx)
			return &struct{ Body []ModelRole }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "model-role-set", Method: http.MethodPut, Path: "/api/v1/models/roles/{role}", Summary: "Give a kind of work to a connection (owner only)", Description: "For the role agent this makes the connection the default of the built-in agent and changes the connection's model.", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Role string `path:"role" enum:"agent,fast,vision,image,stt,tts,embedding"`
			Body struct {
				Connection string `json:"connection" minLength:"1" maxLength:"40"`
				Model      string `json:"model,omitempty" maxLength:"128" doc:"Empty uses the connection's own model"`
			}
		},
		) (*roleOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			m, err := r.Assign(ctx, ai.Role(in.Role), in.Body.Connection, in.Body.Model)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &roleOut{Body: m}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "model-role-clear", Method: http.MethodDelete, Path: "/api/v1/models/roles/{role}", Summary: "Take a kind of work back (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Role string `path:"role" enum:"fast,vision,image,stt,tts,embedding"`
		},
		) (*roleOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			m, err := r.Clear(ctx, ai.Role(in.Role))
			if err != nil {
				return nil, errHTTP(err)
			}
			return &roleOut{Body: m}, nil
		})
}
