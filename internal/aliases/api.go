package aliases

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

var problems = map[error]int{
	ErrKey: http.StatusUnprocessableEntity, ErrRefused: http.StatusUnprocessableEntity, ErrDomain: http.StatusUnprocessableEntity, ErrUnknown: http.StatusUnprocessableEntity,
	ErrNone: http.StatusConflict, ErrLimit: http.StatusServiceUnavailable, ErrUnreachable: http.StatusServiceUnavailable, ErrService: http.StatusServiceUnavailable,
}

func apiErr(err error) error {
	for known, status := range problems {
		if errors.Is(err, known) {
			return api.Coded(status, known.Error(), "the alias service: "+known.Error())
		}
	}
	return api.Err(err)
}

func Register(s *api.Server, svc *Service, recent func(context.Context) error) {
	s.PrefixSchemas(reflect.TypeFor[Status]().PkgPath(), "Alias")
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/aliases" + path, Summary: summary + " (owner only)", Tags: []string{"Mail"}}
	}
	type out struct{ Body Status }
	state := func(ctx context.Context) (*out, error) {
		st, err := svc.Status(ctx)
		return &out{st}, api.Err(err)
	}
	api.Register(s, op("aliases-get", http.MethodGet, "", "The service that makes email aliases"),
		func(ctx context.Context, _ *struct{}) (*out, error) { return state(ctx) })
	api.Register(s, op("aliases-domains", http.MethodGet, "/domains", "The domains the account can make aliases on, asked of the service now"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Domain }, error) {
			l, err := svc.Domains(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []Domain }{l}, nil
		})
	api.Register(s, op("aliases-connect", http.MethodPost, "/connect", "Use an alias service with a key of the owner's account"),
		func(ctx context.Context, in *struct {
			Body struct {
				Service string `json:"service" enum:"simplelogin,addy"`
				Key     string `json:"key" maxLength:"600"`
			}
		},
		) (*out, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.Connect(ctx, in.Body.Service, in.Body.Key); err != nil {
				return nil, apiErr(err)
			}
			return state(ctx)
		})
	api.Register(s, op("aliases-domain", http.MethodPut, "/domain", "Choose where new aliases are made; empty leaves it to the account"),
		func(ctx context.Context, in *struct {
			Body struct {
				Domain string `json:"domain" maxLength:"253"`
			}
		},
		) (*out, error) {
			if err := svc.SetDomain(ctx, in.Body.Domain); err != nil {
				return nil, apiErr(err)
			}
			return state(ctx)
		})
	api.Register(s, op("aliases-disconnect", http.MethodPost, "/disconnect", "Forget the key; the aliases stay at the service"),
		func(ctx context.Context, _ *struct{}) (*out, error) {
			if err := svc.Disconnect(ctx); err != nil {
				return nil, apiErr(err)
			}
			return state(ctx)
		})
}
