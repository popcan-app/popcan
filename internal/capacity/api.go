package capacity

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func Register(s *api.Server, svc *Service) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "system-parallel", Method: http.MethodGet, Path: "/api/v1/system/parallel", Summary: "How many jobs run at once and why", Tags: []string{"Admin"}}, "settings.read"),
		func(context.Context, *struct{}) (*struct{ Body ParallelJobs }, error) {
			return &struct{ Body ParallelJobs }{Body: svc.Status()}, nil
		})
}
