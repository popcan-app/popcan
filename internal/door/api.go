package door

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

type DoorTicket struct {
	URL string `json:"url" doc:"Where the browser goes next. It works once and for 30 seconds"`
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
			Body struct {
				Nonce string `json:"nonce" minLength:"43" maxLength:"64" pattern:"^[A-Za-z0-9_-]+$" doc:"The hash the app's address sent along"`
			}
		},
		) (*struct{ Body DoorTicket }, error) {
			url, err := svc.Enter(ctx, visitorOf(ctx), in.App, in.Body.Nonce)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body DoorTicket }{DoorTicket{URL: url}}, nil
		})
}
