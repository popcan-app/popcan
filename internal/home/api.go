package home

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Overview"

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

func owners(ctx context.Context) bool {
	p, _ := api.PrincipalFrom(ctx)
	return p.Kind == "owner"
}

func apiErr(err error) error {
	if errors.Is(err, ErrInvalid) {
		return huma.Error422UnprocessableEntity("invalid layout")
	}
	return api.Err(err)
}

type HomeLayoutRequest struct {
	Widgets []HomeLayoutEntry `json:"widgets" maxItems:"200"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("home-widgets", http.MethodGet, "/api/v1/home/widgets", "Widgets in the owner's order, hidden ones apart", "widgets.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body HomeWidgets }, error) {
			w, err := svc.Widgets(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body HomeWidgets }{Body: w}, nil
		})
	api.Register(s, op("home-server", http.MethodGet, "/api/v1/home/server", "This server's CPU, memory, disk, uptime and temperature", "servers.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ServerStats }, error) {
			return &struct{ Body ServerStats }{Body: svc.Server(ctx)}, nil
		})
	api.Register(s, op("home-layout-put", http.MethodPut, "/api/v1/home/layout", "Save the order, sizes, tones and hidden widgets", "widgets.write"),
		func(ctx context.Context, in *struct{ Body HomeLayoutRequest }) (*struct{}, error) {
			if !owners(ctx) {
				return &struct{}{}, apiErr(svc.SetLayoutForOthers(ctx, in.Body.Widgets))
			}
			return &struct{}{}, apiErr(svc.SetLayout(ctx, in.Body.Widgets))
		})
	api.Register(s, op("home-layout-reset", http.MethodDelete, "/api/v1/home/layout", "Forget the layout and show every widget again", "widgets.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if !owners(ctx) {
				return &struct{}{}, apiErr(svc.SetLayoutForOthers(ctx, nil))
			}
			return &struct{}{}, apiErr(svc.Reset(ctx))
		})
}
