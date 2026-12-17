package gitssh

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func toHTTP(err error) error {
	text := ""
	if err != nil {
		text = strings.TrimPrefix(strings.TrimPrefix(err.Error(), "gitssh: "), "invalid: ")
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(text)
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(text)
	case errors.Is(err, ErrExists), errors.Is(err, ErrFull):
		return huma.Error409Conflict(text)
	}
	return api.Err(err)
}

// Register adds the owner's endpoints. recent asks for a fresh sign-in: a key is a way in that outlives a session.
func Register(s *api.Server, a *Access, recent func(ctx context.Context) error) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Git access"}}
	}
	owner := func(ctx context.Context) error {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
			return huma.Error403Forbidden("owner only")
		}
		return nil
	}
	api.Register(s, op("git-access", http.MethodGet, "/api/v1/git-access", "Git over SSH to the workspace of skills: its port, the key of the server and the owner's keys (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body GitState }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			st, err := a.State(ctx)
			return &struct{ Body GitState }{Body: st}, toHTTP(err)
		})
	api.Register(s, op("git-keys-add", http.MethodPost, "/api/v1/git-access/keys", "Let a public key clone and push the workspace (owner only, after a fresh sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name,omitempty" maxLength:"60" doc:"Empty takes the comment of the key"`
				Key  string `json:"key" minLength:"1" maxLength:"16384" doc:"The line of the .pub file"`
			}
		},
		) (*struct{ Body GitKey }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			k, err := a.Add(ctx, in.Body.Name, in.Body.Key)
			return &struct{ Body GitKey }{Body: k}, toHTTP(err)
		})
	api.Register(s, op("git-keys-delete", http.MethodDelete, "/api/v1/git-access/keys/{id}", "Take a public key away and end what is connected with it (owner only)"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, toHTTP(a.Delete(ctx, in.ID))
		})
}
