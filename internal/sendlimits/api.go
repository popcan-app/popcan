package sendlimits

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func Register(s *api.Server, svc *Service) {
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "send-limits", Method: http.MethodGet, Path: "/api/v1/send-limits",
		Summary: "How many SMS and mail recipients agents used of their limits, for the server or for one task", Tags: []string{"Settings"},
	}, "settings.read"),
		func(ctx context.Context, in *struct {
			Task string `query:"task" maxLength:"40"`
		},
		) (*struct{ Body SendUsage }, error) {
			u, err := svc.Usage(ctx, in.Task)
			if err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{ Body SendUsage }{Body: u}, nil
		})
}
