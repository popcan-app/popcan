package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("widget not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid widget")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("widget owned by someone else")
	case errors.Is(err, ErrChanged):
		return huma.Error409Conflict("the widget changed since it was shown")
	case errors.Is(err, ErrKeyUsed):
		return huma.Error409Conflict("the key belongs to another tap")
	case errors.Is(err, ErrTooMany):
		return huma.Error409Conflict("too many widgets")
	case errors.Is(err, ErrPaused):
		return huma.Error409Conflict("the widget's skill is paused")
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
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-reveal", Method: http.MethodPost, Path: "/api/v1/widgets/{id}/reveal", Summary: "Show the secret of a widget's reveal block (owner session only)", Tags: tags}, "widgets.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"48"`
			Body struct {
				Block     int    `json:"block" minimum:"0" maximum:"63" doc:"The block's place in the shown widget"`
				UpdatedAt int64  `json:"updatedAt" doc:"updatedAt of the widget the owner looked at"`
				Size      string `json:"size,omitempty" enum:"s,m,l,w" doc:"The size the owner looked at, for a widget with sizes"`
			}
		},
		) (*struct {
			CacheControl string `header:"Cache-Control"`
			Body         widgetdef.Secret
		}, error,
		) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner's own session can open it")
			}
			v, err := svc.Reveal(ctx, in.ID, in.Body.Block, in.Body.UpdatedAt, in.Body.Size)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct {
				CacheControl string `header:"Cache-Control"`
				Body         widgetdef.Secret
			}{"no-store", v}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-render", Method: http.MethodGet, Path: "/api/v1/widgets/{id}/render", Summary: "A widget drawn for a phone's home screen in one size, with the links its presses open", Tags: tags}, "widgets.read"),
		func(ctx context.Context, in *struct {
			ID       string `path:"id" maxLength:"48"`
			Platform string `query:"platform" required:"true" enum:"android,ios"`
			Size     string `query:"size" required:"true" enum:"s,m,l"`
		},
		) (*struct {
			CacheControl string `header:"Cache-Control"`
			Body         PhoneSnapshot
		}, error,
		) {
			v, err := svc.Render(ctx, in.ID, in.Platform, in.Size)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct {
				CacheControl string `header:"Cache-Control"`
				Body         PhoneSnapshot
			}{"no-store", v}, nil
		})
	s.Mux.Handle("GET /api/v1/widgets/events", s.Raw("widgets.read", svc.stream))
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-tap", Method: http.MethodPost, Path: "/api/v1/widgets/{id}/tap", Summary: "Do what the owner pressed on a widget, once for a key (owner session only)", Tags: tags, MaxBodyBytes: 64 << 10}, "widgets.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"48"`
			Body TapRequest
		},
		) (*struct{ Body TapAnswer }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner's own session can press it")
			}
			a, err := svc.Tap(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body TapAnswer }{Body: a}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "widgets-delete", Method: http.MethodDelete, Path: "/api/v1/widgets/{id}", Summary: "Remove a widget", Tags: tags}, "widgets.write"),
		func(ctx context.Context, in *widgetID) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Remove(ctx, "", in.ID))
		})
}
