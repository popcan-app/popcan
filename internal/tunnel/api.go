package tunnel

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// problems are the errors the owner can do something about; the answer carries it as its code.
var problems = map[error]int{
	ErrToken: http.StatusUnprocessableEntity, ErrRights: http.StatusUnprocessableEntity, ErrNames: http.StatusUnprocessableEntity, ErrZone: http.StatusUnprocessableEntity,
	ErrTaken: http.StatusConflict, ErrExists: http.StatusConflict, ErrNone: http.StatusConflict, ErrWorking: http.StatusConflict, ErrNoHost: http.StatusConflict,
	ErrSettings: http.StatusConflict,
	ErrBusy:     http.StatusServiceUnavailable, ErrUnreachable: http.StatusServiceUnavailable, ErrCloudflare: http.StatusServiceUnavailable, ErrHelper: http.StatusServiceUnavailable,
}

func apiErr(err error) error {
	if taken, ok := errors.AsType[*TakenError](err); ok {
		e := &api.CodedError{Code: ErrTaken.Error()}
		e.Title, e.Status, e.Detail = http.StatusText(http.StatusConflict), http.StatusConflict, "the tunnel: "+ErrTaken.Error()
		field := "body.panel"
		if taken.Pages {
			field = "body.pages"
		}
		e.Errors = []*huma.ErrorDetail{{Location: field, Message: ErrTaken.Error()}}
		return e
	}
	for known, status := range problems {
		if errors.Is(err, known) {
			return api.Coded(status, known.Error(), "the tunnel: "+known.Error())
		}
	}
	return api.Err(err)
}

type Overview struct {
	Status
	TokenURL string `json:"tokenUrl" doc:"Cloudflare's form for a new token with the rights Popcan needs"`
}

func Register(s *api.Server, h *Service, recent func(context.Context) error, apps func(context.Context) bool) {
	s.PrefixSchemas(reflect.TypeFor[Overview]().PkgPath(), "Tunnel")
	tags := []string{"Settings"}
	type out struct{ Body Overview }
	state := func(ctx context.Context) (*out, error) {
		st, err := h.Status(ctx)
		return &out{Overview{Status: st, TokenURL: TokenURL}}, api.Err(err)
	}
	api.Register(s, huma.Operation{OperationID: "tunnel-get", Method: http.MethodGet, Path: "/api/v1/tunnel", Summary: "The tunnel in the owner's Cloudflare account (owner only)", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*out, error) { return state(ctx) })
	api.Register(s, huma.Operation{OperationID: "tunnel-zones", Method: http.MethodPost, Path: "/api/v1/tunnel/zones", Summary: "The domains a Cloudflare token reaches; the token is not kept (owner only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Body struct {
				Token string `json:"token" maxLength:"512"`
			}
		},
		) (*struct{ Body []Zone }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			z, err := h.Zones(ctx, in.Body.Token)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []Zone }{z}, nil
		})
	api.Register(s, huma.Operation{OperationID: "tunnel-connect", Method: http.MethodPost, Path: "/api/v1/tunnel/connect", Summary: "Make a tunnel and its DNS records at Cloudflare and open Popcan under them (owner only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Body struct {
				Token string `json:"token" maxLength:"512"`
				Zone  string `json:"zone" maxLength:"36" doc:"The id of the domain"`
				Panel string `json:"panel" maxLength:"63" doc:"The name of the panel below the domain, without dots"`
				Pages string `json:"pages,omitempty" maxLength:"63" doc:"The name of published pages below the domain, without dots; empty for none"`
			}
		},
		) (*out, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := h.Connect(ctx, Choice{Token: in.Body.Token, Zone: in.Body.Zone, Panel: in.Body.Panel, Pages: in.Body.Pages}); err != nil {
				return nil, apiErr(err)
			}
			return state(ctx)
		})
	api.Register(s, huma.Operation{OperationID: "tunnel-disconnect", Method: http.MethodPost, Path: "/api/v1/tunnel/disconnect", Summary: "Close the tunnel and take back what Popcan made at Cloudflare (owner only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Body struct {
				Token string `json:"token,omitempty" maxLength:"512" doc:"A new token when the kept one no longer works"`
				Leave bool   `json:"leave,omitempty" doc:"Forget the tunnel here and leave what is at Cloudflare"`
			}
		},
		) (*out, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := h.Disconnect(ctx, in.Body.Token, in.Body.Leave); err != nil {
				return nil, apiErr(err)
			}
			return state(ctx)
		})
	api.Register(s, api.Switched(huma.Operation{OperationID: "tunnel-apps", Method: http.MethodPut, Path: "/api/v1/tunnel/apps", DefaultStatus: http.StatusNoContent, Summary: "Give every app on the server a name of its own below the tunnel's domain, or take the names back (owner only)", Tags: tags}, apps),
		func(ctx context.Context, in *struct {
			Body struct {
				On bool `json:"on"`
			}
		},
		) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return done(h.OpenApps(ctx, in.Body.On))
		})
	api.Register(s, api.Switched(huma.Operation{OperationID: "tunnel-apps-again", Method: http.MethodPost, Path: "/api/v1/tunnel/apps/again", DefaultStatus: http.StatusNoContent, Summary: "Look at the names of the apps at Cloudflare again (owner only)", Tags: tags}, apps),
		func(ctx context.Context, in *struct {
			Body struct {
				Token string `json:"token,omitempty" maxLength:"512" doc:"A new token when the kept one no longer works"`
			}
		},
		) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return done(h.LookAgain(ctx, in.Body.Token))
		})
}

func done(err error) (*struct{}, error) {
	if err != nil {
		return nil, apiErr(err)
	}
	return nil, nil //nolint:nilnil // an answer without a body
}
