package devicekeys

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

func errHTTP(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("a key needs a name")
	case errors.Is(err, ErrLimit):
		return api.Coded(http.StatusConflict, "limit", "there are too many keys for this app")
	case errors.Is(err, ErrOld):
		return huma.NewError(http.StatusPreconditionRequired, "sign in again to continue")
	}
	return api.Err(err)
}

type AppPath struct {
	App string `path:"app" maxLength:"40"`
}

type KeyPath struct {
	AppPath
	ID string `path:"id" maxLength:"40"`
}

type DeviceKeyName struct {
	Name string `json:"name" minLength:"1" maxLength:"80" doc:"The device or program the key is for"`
}

type createIn struct {
	AppPath
	Body DeviceKeyName
}

type body[T any] struct{ Body T }

func answer[T any](v T, err error) (*body[T], error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &body[T]{v}, nil
}

// Recent refuses who signed in too long ago to make a key: with ErrOld a member, with an answer of its own the owner.
type Recent struct {
	Owner  func(ctx context.Context) error
	Member func(ctx context.Context, person, token string) error
}

// Register adds the operations whether the part is on or not. While svc is nil it is off.
func Register(s *api.Server, svc Service, on func(context.Context) bool, recent Recent) {
	works := func(ctx context.Context) bool { return svc != nil && on(ctx) }
	op := func(id, method, path, summary string) huma.Operation {
		return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1" + path, Summary: summary, Tags: []string{"Server apps"}}, works)
	}
	owner := func(context.Context) (string, error) { return "", nil }
	add(s, svc, owner, recent.Owner,
		op("device-keys-list", http.MethodGet, "/server-apps/{app}/keys", "The keys of devices that open an app, also those of the people who may open it (owner only)"),
		op("device-keys-create", http.MethodPost, "/server-apps/{app}/keys", "Make a key for one device that opens this app and nothing else (owner only, recent sign-in)"),
		op("device-keys-end", http.MethodDelete, "/server-apps/{app}/keys/{id}", "End the key of a device at once (owner only)"),
	)
	add(s, svc, memberOf,
		func(ctx context.Context) error {
			who, err := memberOf(ctx)
			if err != nil {
				return err
			}
			if err := recent.Member(ctx, who, api.RequestFrom(ctx).Session); err != nil {
				return errHTTP(err)
			}
			return nil
		},
		api.Members(op("me-keys-list", http.MethodGet, "/me/apps/{app}/keys", "This person's keys of devices for an app (members only)")),
		api.Members(op("me-keys-create", http.MethodPost, "/me/apps/{app}/keys", "Make a key for one device that opens this app and nothing else (members only, recent sign-in)")),
		api.Members(op("me-keys-end", http.MethodDelete, "/me/apps/{app}/keys/{id}", "End the key of a device of this person at once (members only)")),
	)
}

// memberOf refuses the owner, for whom an empty person would open the keys of everybody.
func memberOf(ctx context.Context) (string, error) {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind != auth.KindMember || p.Person == "" {
		return "", api.Coded(http.StatusForbidden, "owner", "this is for the people the owner invited")
	}
	return p.Person, nil
}

func add(s *api.Server, svc Service, whose func(context.Context) (string, error), recent func(context.Context) error, list, create, end huma.Operation) {
	api.Register(s, list, func(ctx context.Context, in *AppPath) (*body[DeviceKeys], error) {
		who, err := whose(ctx)
		if err != nil {
			return nil, err
		}
		return answer(svc.List(ctx, who, in.App))
	})
	api.Register(s, create, func(ctx context.Context, in *createIn) (*body[NewDeviceKey], error) {
		who, err := whose(ctx)
		if err != nil {
			return nil, err
		}
		if err := recent(ctx); err != nil {
			return nil, err
		}
		return answer(svc.Create(ctx, who, api.RequestFrom(ctx).Session, in.App, in.Body.Name))
	})
	api.Register(s, end, func(ctx context.Context, in *KeyPath) (*struct{}, error) {
		who, err := whose(ctx)
		if err != nil {
			return nil, err
		}
		if err := svc.End(ctx, who, in.App, in.ID); err != nil {
			return nil, errHTTP(err)
		}
		return &struct{}{}, nil
	})
}
