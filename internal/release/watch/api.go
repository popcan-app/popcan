package watch

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type body struct{ Body ReleaseStatus }

func Register(s *api.Server, svc *Service) {
	tags := []string{"Version"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "release-get", Method: http.MethodGet, Path: "/api/v1/release", Summary: "Which version of Popcan runs, what it was tried with and which one is newer", Tags: tags}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*body, error) {
			return &body{svc.Status(ctx)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "release-look", Method: http.MethodPost, Path: "/api/v1/release/look", Summary: "Look for a newer version of Popcan now and check its signature. Nothing is fetched or installed", Tags: tags}, "settings.write"),
		func(ctx context.Context, _ *struct{}) (*body, error) {
			r, err := svc.Look(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &body{r}, nil
		})
}
