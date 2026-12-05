package housekeeping

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type CleanupResult struct {
	Freed int64         `json:"freed"`
	Items []CleanupItem `json:"items"`
}

func Register(s *api.Server, svc *Service) {
	tags := []string{"Storage"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "storage-usage", Method: http.MethodGet, Path: "/api/v1/storage", Summary: "Disk use of the data directory by kind", Tags: tags}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body StorageUsage }, error) {
			u, err := svc.Usage(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body StorageUsage }{Body: u}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "cleanup-plan", Method: http.MethodGet, Path: "/api/v1/storage/cleanup", Summary: "What a clean-up would remove now under the retention settings", Tags: tags}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []CleanupItem }, error) {
			items, err := svc.Plan(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body []CleanupItem }{Body: items}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "cleanup-run", Method: http.MethodPost, Path: "/api/v1/storage/cleanup", Summary: "Remove what the plan lists for the chosen items", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Items []string `json:"items" minItems:"1" maxItems:"16"`
			}
		},
		) (*struct{ Body CleanupResult }, error) {
			freed, err := svc.CleanUp(ctx, in.Body.Items)
			switch {
			case errors.Is(err, ErrUnknownItem):
				return nil, huma.Error422UnprocessableEntity("unknown item")
			case errors.Is(err, ErrBusy):
				return nil, huma.Error409Conflict("a clean-up is running")
			case err != nil:
				return nil, api.Err(err)
			}
			items, err := svc.Plan(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body CleanupResult }{Body: CleanupResult{Freed: freed, Items: items}}, nil
		})
}
