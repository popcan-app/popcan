package push

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type Sessions interface {
	SessionExpiry(ctx context.Context, token string) (time.Time, bool, error)
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("this device gets no push notifications")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("this is not a push service of a browser")
	case errors.Is(err, ErrFull):
		return api.Coded(http.StatusConflict, "too-many", "too many devices; end one first")
	case errors.Is(err, ErrSecret):
		return api.Coded(http.StatusServiceUnavailable, "no-key", "the key for push notifications cannot be opened")
	case errors.Is(err, ErrGone):
		return api.Coded(http.StatusGone, "ended", "the browser ended this, so the device was taken off the list")
	case errors.Is(err, ErrRefused):
		return api.Coded(http.StatusBadGateway, "refused", "the push service of this browser refused the notice")
	case errors.Is(err, ErrAway):
		return api.Coded(http.StatusBadGateway, "unreached", "the push service of this browser did not answer")
	}
	return api.Err(err)
}

func Register(s *api.Server, svc *Service, sessions Sessions) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Push"}}
	}
	type device struct{ Body PushDevice }
	type idIn struct {
		ID string `path:"id" maxLength:"40"`
	}
	by := func(ctx context.Context) (SignedIn, error) {
		if err := api.OwnerOnly(ctx); err != nil {
			return SignedIn{}, err
		}
		r := api.RequestFrom(ctx)
		ends, _, err := sessions.SessionExpiry(ctx, r.Session)
		if err != nil {
			return SignedIn{}, huma.Error403Forbidden("only the owner's own session can do this")
		}
		return SignedIn{Session: r.Session, Ends: ends, UserAgent: r.UserAgent}, nil
	}

	api.Register(s, op("push-devices", http.MethodGet, "/api/v1/push/devices", "Browsers that get push notifications (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []PushDevice }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			all, err := svc.Devices(ctx)
			return &struct{ Body []PushDevice }{Body: all}, errHTTP(err)
		})
	api.Register(s, op("push-key", http.MethodPost, "/api/v1/push/key", "The public key a browser subscribes with, made on the first call (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Key string `json:"key"`
			}
		}, error,
		) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			out := &struct {
				Body struct {
					Key string `json:"key"`
				}
			}{}
			var err error
			out.Body.Key, err = svc.Key(ctx)
			return out, errHTTP(err)
		})
	api.Register(s, op("push-device-add", http.MethodPost, "/api/v1/push/devices", "Send push notifications to this browser (owner only)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Subscription
				Words bool `json:"words,omitempty" doc:"Show what a notice says, on the locked screen too"`
			}
		},
		) (*device, error) {
			who, err := by(ctx)
			if err != nil {
				return nil, err
			}
			d, err := svc.Add(ctx, in.Body.Subscription, in.Body.Words, who)
			return &device{d}, errHTTP(err)
		})
	api.Register(s, op("push-device-renew", http.MethodPut, "/api/v1/push/here", "Say that this browser is still there; 404 when it was ended (owner only)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Subscription
				Was string `json:"was,omitempty" maxLength:"1024" doc:"The address before, when the push service gave a new one"`
			}
		},
		) (*device, error) {
			who, err := by(ctx)
			if err != nil {
				return nil, err
			}
			d, err := svc.Renew(ctx, in.Body.Was, in.Body.Subscription, who)
			return &device{d}, errHTTP(err)
		})
	api.Register(s, op("push-device-words", http.MethodPatch, "/api/v1/push/devices/{id}", "Choose whether notices show what they say there (owner only)"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Words bool `json:"words"`
			}
		},
		) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.SetWords(ctx, in.ID, in.Body.Words))
		})
	api.Register(s, op("push-device-delete", http.MethodDelete, "/api/v1/push/devices/{id}", "End push notifications to a browser (owner only)"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.Remove(ctx, in.ID))
		})
	api.Register(s, op("push-device-test", http.MethodPost, "/api/v1/push/devices/{id}/test", "Send a test notice now (owner only)"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.Test(ctx, in.ID))
		})
}
