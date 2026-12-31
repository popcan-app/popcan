package homebox

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
)

const base = "/api/v1/numbers/boxes"

func apiErr(err error) error {
	if e, ok := errors.AsType[*fritzbox.Error](err); ok {
		return api.Coded(http.StatusConflict, string(e.Fault), "the box did not do this")
	}
	switch {
	case errors.Is(err, ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, "not-built", "this version of Popcan cannot do this yet")
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("check the fields")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many services")
	case errors.Is(err, ErrExists):
		return api.Coded(http.StatusConflict, "exists", "this box is connected already")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, "busy", "the box is being set up")
	}
	return api.Err(err)
}

type (
	reply struct{ Body NumbersBox }
	path  struct {
		ID string `path:"id" maxLength:"40"`
	}
	with[T any] struct {
		ID   string `path:"id" maxLength:"40"`
		Body T
	}
)

func register[I any](s *api.Server, svc Service, id, method, at, summary string, do func(ctx context.Context, in *I) (NumbersBox, error)) {
	op := api.Scoped(huma.Operation{OperationID: id, Method: method, Path: base + at, Summary: summary, Tags: []string{"Numbers"}}, "numbers.write")
	api.Register(s, op, func(ctx context.Context, in *I) (*reply, error) {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
			return nil, huma.Error403Forbidden("only the owner's own session can do this")
		}
		if svc == nil {
			return nil, apiErr(ErrNotBuilt)
		}
		b, err := do(ctx, in)
		if err != nil {
			return nil, apiErr(err)
		}
		return &reply{b}, nil
	})
}

// Register adds the operations for the owner's session. Without a service they answer not-built.
func Register(s *api.Server, svc Service, recent func(context.Context) error) {
	register(s, svc, "numbers-boxes-create", http.MethodPost, "", "Connect a FRITZ!Box in the home network with the password of its administrator; Popcan makes its own user, codes and a telephone, for which the box may wait about two minutes for a press of any button, so call it when the owner is there", func(ctx context.Context, in *struct{ Body NumbersBoxInput }) (NumbersBox, error) {
		return svc.Create(ctx, in.Body)
	})
	register(s, svc, "numbers-boxes-get", http.MethodGet, "/{id}", "A box with the steps of its setup, its numbers and how it confirms", func(ctx context.Context, in *path) (NumbersBox, error) {
		return svc.Get(ctx, in.ID)
	})
	register(s, svc, "numbers-boxes-update", http.MethodPut, "/{id}", "Change the address or the accepted certificate of a box, or make Popcan's own user on it anew with the password of the administrator", func(ctx context.Context, in *with[NumbersBoxChange]) (NumbersBox, error) {
		if in.Body.Certificate != "" {
			if err := recent(ctx); err != nil {
				return NumbersBox{}, err
			}
		}
		return svc.Update(ctx, in.ID, in.Body)
	})
	register(s, svc, "numbers-boxes-refresh", http.MethodPost, "/{id}/refresh", "Sign in again and read the box anew, also after it refused the password", func(ctx context.Context, in *path) (NumbersBox, error) {
		return svc.Refresh(ctx, in.ID)
	})
	register(s, svc, "numbers-boxes-phone", http.MethodPost, "/{id}/phone", "Make Popcan a telephone on the box for one number; the box waits about two minutes for a press of any button, so call it when the owner is there", func(ctx context.Context, in *with[NumbersBoxPhoneInput]) (NumbersBox, error) {
		return svc.MakePhone(ctx, in.ID, in.Body)
	})
	register(s, svc, "numbers-boxes-phone-stop", http.MethodPost, "/{id}/phone/stop", "Stop the setup that waits for a press; the box counts it as failed", func(ctx context.Context, in *path) (NumbersBox, error) {
		return svc.StopPhone(ctx, in.ID)
	})
	register(s, svc, "numbers-boxes-confirm", http.MethodPut, "/{id}/confirm", "Choose how Popcan confirms an SMS on the box: its own telephone, a code of an authenticator app or a press", func(ctx context.Context, in *with[NumbersBoxConfirmInput]) (NumbersBox, error) {
		return svc.SetConfirm(ctx, in.ID, in.Body)
	})
}
