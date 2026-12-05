package widgets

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
		return huma.Error404NotFound("widget not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid widget")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("widget owned by someone else")
	case errors.Is(err, ErrTooMany):
		return huma.Error409Conflict("too many widgets")
	}
	return api.Err(err)
}

type widgetID struct {
	ID string `path:"id" maxLength:"48"`
}

func Register(s *api.Server, svc *Service) {
	tags := []string{"Widgets"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-list", Method: http.MethodGet, Path: "/api/v1/widgets", Summary: "Widgets made by skills and agents, with the owner's layout", Tags: tags}, "widgets.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Widget }, error) {
			ws, err := svc.List(ctx, "")
			return &struct{ Body []Widget }{Body: ws}, apiErr(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-layout", Method: http.MethodPut, Path: "/api/v1/widgets/{id}/layout", Summary: "Change a widget's size, tone, position or visibility", Tags: tags}, "widgets.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"48"`
			Body Layout
		},
		) (*struct{ Body Widget }, error) {
			w, err := svc.SetLayout(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body Widget }{Body: w}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-delete", Method: http.MethodDelete, Path: "/api/v1/widgets/{id}", Summary: "Remove a widget", Tags: tags}, "widgets.write"),
		func(ctx context.Context, in *widgetID) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Remove(ctx, "", in.ID))
		})
}
