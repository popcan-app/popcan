package usage

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func Register(s *api.Server, svc *Service, budget func(context.Context) int64) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "usage-get", Method: http.MethodGet, Path: "/api/v1/usage", Summary: "Token, run, client and device usage per day", Tags: []string{"Usage"}}, "usage.read"),
		func(ctx context.Context, in *struct {
			Days int `query:"days" minimum:"0" maximum:"90"`
		},
		) (*struct{ Body UsageReport }, error) {
			var b int64
			if budget != nil {
				b = budget(ctx)
			}
			r, err := svc.Report(ctx, in.Days, b)
			if err != nil {
				return nil, huma.Error500InternalServerError("storage failure")
			}
			return &struct{ Body UsageReport }{Body: r}, nil
		})
}
