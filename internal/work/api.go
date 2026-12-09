package work

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/slots"
)

type Holdings struct {
	Works []View              `json:"works"`
	Named slots.NamedSnapshot `json:"named"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "works-list", Method: http.MethodGet, Path: "/api/v1/works", Summary: "Live works: what each holds and waits for, and the queue of server-level resources", Tags: []string{"Slots"}}, "devices.read"),
		func(context.Context, *struct{}) (*struct{ Body Holdings }, error) {
			return &struct{ Body Holdings }{Body: Holdings{Works: svc.List(), Named: svc.Named()}}, nil
		})
}
