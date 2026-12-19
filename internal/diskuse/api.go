package diskuse

import (
	"context"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func Register(s *api.Server, svc *Service) {
	s.PrefixSchemas(reflect.TypeFor[Breakdown]().PkgPath(), "Disk")
	api.Register(s, api.Scoped(huma.Operation{OperationID: "storage-breakdown", Method: http.MethodGet, Path: "/api/v1/storage/disk", Summary: "What takes the disk the phone lives on: the phone, Popcan's images and data, and the rest", Tags: []string{"Storage"}}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Breakdown }, error) {
			return &struct{ Body Breakdown }{Body: svc.Breakdown(ctx)}, nil
		})
}
