package signin

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/vault"
)

// SignInView is a request as the owner's panel sees it. Reason is the agent's text.
type SignInView struct {
	ID        string        `json:"id"`
	Status    string        `json:"status" enum:"pending,answered,denied,expired"`
	Who       string        `json:"who" doc:"The agent or client that asks"`
	Reason    string        `json:"reason" doc:"The agent's own words"`
	Label     string        `json:"label"`
	Package   string        `json:"package,omitempty"`
	Site      string        `json:"site,omitempty"`
	Fields    []SignInField `json:"fields"`
	Changed   bool          `json:"changed" doc:"The app is signed with another certificate than when its saved sign-in was last used"`
	ExpiresAt int64         `json:"expiresAt"`
	Nonce     string        `json:"nonce,omitempty"`
	Saved     []SavedSignIn `json:"saved" doc:"Sign-ins of this app or site already in Stash"`
}

func FieldsOf(names []string) []SignInField {
	out := make([]SignInField, 0, len(names))
	for _, n := range names {
		out = append(out, fieldOf(n))
	}
	return out
}

func (s *Service) view(ctx context.Context, t Ticket) SignInView {
	v := SignInView{
		ID: t.ID, Status: t.Status, Who: t.Who, Reason: t.Reason, Label: t.Label, Package: t.App, Site: t.Site, Fields: FieldsOf(t.Asked), Changed: t.Changed, ExpiresAt: t.ExpiresAt,
	}
	v.Nonce, v.Saved = s.Private(ctx, t)
	return v
}

func apiErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrClosed):
		return huma.Error409Conflict("this request is already answered or expired")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("fill in every field with one line of text")
	case errors.Is(err, vault.ErrFull):
		return huma.Error409Conflict("Stash is full")
	}
	return api.Err(err)
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner's own session can answer")
	}
	return nil
}

func Register(s *api.Server, svc *Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Stash"}}
	}
	api.Register(s, op("signin-get", http.MethodGet, "/api/v1/signin/{id}", "A sign-in an agent asks for (owner session only)"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{ Body SignInView }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			t, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SignInView }{Body: svc.view(ctx, t)}, nil
		})
	api.Register(s, op("signin-answer", http.MethodPost, "/api/v1/signin/{id}/answer", "Give the sign-in, pick a saved one or refuse (owner session only); 409 when it is already answered or expired"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Nonce  string            `json:"nonce"`
				Values map[string]string `json:"values,omitempty"`
				Saved  string            `json:"saved,omitempty"`
				Deny   bool              `json:"deny,omitempty"`
			}
		},
		) (*struct{ Body SignInView }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			a := Answer{Values: in.Body.Values, Saved: in.Body.Saved, Deny: in.Body.Deny}
			if a.Values == nil {
				a.Values = map[string]string{}
			}
			t, err := svc.Answer(ctx, in.ID, in.Body.Nonce, a)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SignInView }{Body: svc.view(ctx, t)}, nil
		})
}
