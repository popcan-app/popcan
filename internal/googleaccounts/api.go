package googleaccounts

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
)

type Accounts struct {
	Accounts []string `json:"accounts" doc:"Addresses of the Google accounts on the phone"`
	SignIn   *SignIn  `json:"signIn,omitempty" doc:"The sign-in that is open now"`
}

func apiErr(err error) error {
	switch {
	case errors.Is(err, errNoStore):
		return huma.Error409Conflict("Popcan Store is not running on the phone")
	case errors.Is(err, agreements.ErrOff), errors.Is(err, agreements.ErrPending), errors.Is(err, agreements.ErrPhone):
		return huma.Error409Conflict("Google services are not running on the phone")
	}
	return devicesapi.Err(err)
}

// Register adds the accounts API. An address is in a body only, so it never gets into a URL, a log or the audit.
func Register(s *api.Server, g *Service) {
	s.PrefixSchemas(reflect.TypeFor[SignIn]().PkgPath(), "Google")
	const path = "/api/v1/device/google-accounts"
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Devices"}}
	}
	answer := func(list []string, err error) (*struct{ Body Accounts }, error) {
		if err != nil {
			return nil, apiErr(err)
		}
		return &struct{ Body Accounts }{Body: Accounts{Accounts: list, SignIn: g.current(false)}}, nil
	}
	api.Register(s, op("google-accounts-list", http.MethodGet, path, "Google accounts on the phone (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Accounts }, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			return answer(g.List(ctx))
		})
	api.Register(s, op("google-accounts-remove", http.MethodPost, path+"/remove", "Remove a Google account from the phone (owner only)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Email string `json:"email" minLength:"3" maxLength:"320"`
			}
		},
		) (*struct{ Body Accounts }, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			return answer(g.Remove(ctx, in.Body.Email))
		})
	api.Register(s, op("google-accounts-sign-in", http.MethodPost, path+"/sign-in", "Open Google's sign-in on a display of its own; only the owner sees it (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body SignIn }, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			in, err := g.Start(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SignIn }{Body: in}, nil
		})
	api.Register(s, op("google-accounts-sign-in-end", http.MethodDelete, path+"/sign-in", "Close Google's sign-in (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if _, err := agreements.Owner(ctx); err != nil {
				return nil, err
			}
			g.End(ctx)
			return &struct{}{}, nil
		})
	registerStore(s, g)
}
