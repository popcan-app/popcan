package appupdates

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid source")
	case errors.Is(err, ErrLimit):
		return huma.Error409Conflict("too many sources")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Apps"}}, scope)
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("apps-update-sources", http.MethodGet, "/api/v1/apps/update-sources", "List app update sources", "devices.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Source }, error) {
			out, err := svc.Sources(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []Source }{Body: out}, nil
		})
	api.Register(s, op("apps-update-sources-add", http.MethodPost, "/api/v1/apps/update-sources", "Add an F-Droid index v2 repository", "devices.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"100"`
				URL  string `json:"url" minLength:"9" maxLength:"2048" doc:"The repository's https address, the folder holding entry.json"`
			}
		},
		) (*struct{ Body Source }, error) {
			src, err := svc.AddSource(ctx, in.Body.Name, in.Body.URL)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body Source }{Body: src}, nil
		})
	api.Register(s, op("apps-update-sources-delete", http.MethodDelete, "/api/v1/apps/update-sources/{source}", "Remove an app update source", "devices.write"),
		func(ctx context.Context, in *struct {
			Source string `path:"source" maxLength:"64"`
		},
		) (*struct{}, error) {
			return nil, apiErr(svc.DeleteSource(ctx, in.Source))
		})
	api.Register(s, op("apps-updates", http.MethodGet, "/api/v1/apps/updates", "Updates found for installed apps", "devices.read"),
		func(context.Context, *struct{}) (*struct{ Body []Update }, error) {
			return &struct{ Body []Update }{Body: svc.Updates()}, nil
		})
	api.Register(s, op("apps-updates-check", http.MethodPost, "/api/v1/apps/updates/check", "Check every source now", "devices.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Update }, error) {
			if err := svc.Check(ctx); err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []Update }{Body: svc.Updates()}, nil
		})
}
