package signin

import (
	"cmp"
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/inbox"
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
	OnPhone   bool          `json:"onPhone,omitempty" doc:"The owner signs in on the phone themselves, or did once this is answered"`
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
		ID: t.ID, Status: t.Status, Who: t.Who, Reason: t.Reason, Label: t.Label, Package: t.App, Site: t.Site, Fields: FieldsOf(t.Asked), Changed: t.Changed, ExpiresAt: t.ExpiresAt, OnPhone: t.ByOwner,
	}
	v.Nonce, v.Saved = s.Private(ctx, t)
	return v
}

func apiErr(err error) error {
	if gone, ok := errors.AsType[*EndedError](err); ok {
		return api.Coded(http.StatusConflict, "no-effect", gone.Why)
	}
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
	api.Register(s, op("signin-answer", http.MethodPost, "/api/v1/signin/{id}/answer", "Give the sign-in for one time or to keep, pick a saved one, sign in on the phone yourself, or refuse (owner session only); 409 when it is already answered or expired, with the code no-effect when nobody waits for it any more"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Nonce  string            `json:"nonce"`
				Values map[string]string `json:"values,omitempty" doc:"What the owner typed; it is typed once and not kept unless save is set"`
				Save   bool              `json:"save,omitempty" doc:"Keep the typed values in Stash"`
				Saved  string            `json:"saved,omitempty"`
				Deny   bool              `json:"deny,omitempty"`

				OnPhone  bool   `json:"onPhone,omitempty" doc:"The owner is going to sign in on the phone themselves; the request stays open for at least 30 minutes"`
				SignedIn bool   `json:"signedIn,omitempty" doc:"The owner has signed in on the phone, and the agent goes on"`
				Place    string `json:"place,omitempty" enum:"home,bell,inbox,chat,app,task,voice" doc:"Where the owner answers, for the other windows"`
			}
		},
		) (*struct{ Body SignInView }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			a := Answer{Values: in.Body.Values, Save: in.Body.Save, Saved: in.Body.Saved, Deny: in.Body.Deny, OnPhone: in.Body.OnPhone, SignedIn: in.Body.SignedIn}
			chosen := 0
			for _, c := range []bool{len(a.Values) > 0, a.Saved != "", a.Deny, a.OnPhone, a.SignedIn} {
				if c {
					chosen++
				}
			}
			if chosen > 1 {
				return nil, huma.Error422UnprocessableEntity("choose one answer")
			}
			if a.Values == nil {
				a.Values = map[string]string{}
			}
			t, err := svc.Answer(inbox.In(ctx, cmp.Or(in.Body.Place, inbox.InPanel)), in.ID, in.Body.Nonce, a)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SignInView }{Body: svc.view(ctx, t)}, nil
		})
}
