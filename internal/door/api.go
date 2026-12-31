package door

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type DoorTicket struct {
	URL string `json:"url" doc:"Where the browser goes next. It works once and for 30 seconds"`
}

type DoorOpening struct {
	Action string `json:"action" doc:"Where the panel sends the form"`
	Ticket string `json:"ticket" doc:"Goes along as the field ticket. It works once and for 30 seconds"`
	Frame  bool   `json:"frame" doc:"The page works in a frame of the panel"`
}

func errHTTP(err error) error {
	switch {
	case errors.Is(err, ErrNoApp):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrClosed):
		return api.Coded(http.StatusForbidden, "closed", "the owner has not opened this app for you")
	case errors.Is(err, ErrSignedOut):
		return huma.Error401Unauthorized("sign in first")
	case errors.Is(err, ErrNoAddress):
		return api.Coded(http.StatusConflict, "address", "apps have no address yet")
	}
	return api.Err(err)
}

func visitorOf(ctx context.Context) Visitor {
	p, _ := api.PrincipalFrom(ctx)
	return Visitor{Session: auth.HashToken(api.RequestFrom(ctx).Session), Person: p.Person}
}

// Register adds the operation whether the part is on or not. While svc is nil it is off.
func Register(s *api.Server, svc Service, on func(context.Context) bool) {
	op := huma.Operation{OperationID: "door-enter", Method: http.MethodPost, Path: "/api/v1/door/{app}/enter", Summary: "Let this browser into an app (the owner's session or a member who may open it)", Tags: []string{"Server apps"}}
	api.Register(s, api.Switched(api.Members(op), func(ctx context.Context) bool { return svc != nil && on(ctx) }),
		func(ctx context.Context, in *struct {
			App  string `path:"app" maxLength:"40"`
			Page string `query:"page" maxLength:"63" doc:"The service of the page to open. Without it the main page"`
			Body struct {
				Nonce string `json:"nonce" minLength:"43" maxLength:"64" pattern:"^[A-Za-z0-9_-]+$" doc:"The hash the app's address sent along"`
			}
		},
		) (*struct{ Body DoorTicket }, error) {
			url, err := svc.Enter(ctx, visitorOf(ctx), spec.PageKey(in.App, in.Page), in.Body.Nonce)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body DoorTicket }{DoorTicket{URL: url}}, nil
		})
	open := huma.Operation{OperationID: "door-open", Method: http.MethodPost, Path: "/api/v1/door/{app}/open", Summary: "Open an app from the panel, signed in where Popcan can do that (the owner's session or a member who may open it)", Tags: []string{"Server apps"}}
	api.Register(s, api.Switched(api.Members(open), func(ctx context.Context) bool { return svc != nil && on(ctx) }),
		func(ctx context.Context, in *struct {
			App  string `path:"app" maxLength:"40"`
			Page string `query:"page" maxLength:"63" doc:"The service of the page to open. Without it the main page"`
			Self bool   `query:"self" doc:"Only let the browser in: the visitor signs in to the app themselves"`
			Once bool   `query:"once" doc:"The owner said yes to being signed in this time. Without it that happens only where they chose it for every time"`
		},
		) (*struct{ Body DoorOpening }, error) {
			o, err := svc.Open(ctx, visitorOf(ctx), spec.PageKey(in.App, in.Page), in.Self, in.Once)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body DoorOpening }{DoorOpening(o)}, nil
		})
}
