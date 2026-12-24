package upkeep

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func Register(s *api.Server, svc *Service) {
	tags := []string{"Service time"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "upkeep-status", Method: http.MethodGet, Path: "/api/v1/upkeep", Summary: "When service time comes next and what it did last time", Tags: tags}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ServiceTime }, error) {
			return &struct{ Body ServiceTime }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "upkeep-run", Method: http.MethodPost, Path: "/api/v1/upkeep/run", Summary: "Start service time now, for as long as the window lasts (owner session only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			err := svc.RunNow(ctx)
			if errors.Is(err, ErrBusy) {
				return nil, huma.Error409Conflict("service time is running")
			}
			if err != nil {
				return nil, api.Err(err)
			}
			return nil, nil
		})
}
