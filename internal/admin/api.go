package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Admin"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrCurrent):
		return huma.Error409Conflict("sign out to end the current session")
	case errors.Is(err, ErrNoRestart):
		return api.Coded(http.StatusConflict, "unavailable", "nothing starts Popcan again on this host; restart it where you installed it")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, "busy", "a backup or work on the phone is going on; restart when it is done")
	case errors.Is(err, ErrConfirm):
		return huma.Error422UnprocessableEntity("type the confirmation word")
	}
	return api.Err(err)
}

func owner(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("owner only")
	}
	return nil
}

func op(id, method, path, summary string) huma.Operation {
	return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}
}

func Register(s *api.Server, svc *Service, signIns api.SignIns, window func(context.Context) time.Duration) {
	recent := func(ctx context.Context) error { return api.RecentOwner(ctx, signIns, window(ctx), svc.now()) }
	registerRestart(s, svc, recent)
	api.Register(s, op("sessions-list", http.MethodGet, "/api/v1/sessions", "Signed-in browsers, the current one first"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []AdminSession }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			out, err := svc.Sessions(ctx, api.RequestFrom(ctx).Session)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []AdminSession }{Body: out}, nil
		})
	api.Register(s, op("session-revoke", http.MethodDelete, "/api/v1/sessions/{id}", "Sign out another browser"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"16"`
		},
		) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.RevokeSession(ctx, in.ID, api.RequestFrom(ctx).Session))
		})
	api.Register(s, op("sessions-revoke-others", http.MethodDelete, "/api/v1/sessions", "Sign out every other browser"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Revoked int `json:"revoked"`
			}
		}, error,
		) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			n, err := svc.RevokeOtherSessions(ctx, api.RequestFrom(ctx).Session)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					Revoked int `json:"revoked"`
				}
			}{}
			o.Body.Revoked = n
			return o, nil
		})
	api.Register(s, op("tokens-list", http.MethodGet, "/api/v1/tokens", "API tokens, newest first (never their values)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []AdminToken }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			out, err := svc.Tokens(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []AdminToken }{Body: out}, nil
		})
	api.Register(s, api.Scoped(op("system-about", http.MethodGet, "/api/v1/system/about", "Version and runtime facts"), "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AdminAbout }, error) {
			return &struct{ Body AdminAbout }{Body: svc.About(ctx)}, nil
		})
	api.Register(s, api.Scoped(op("system-doctor", http.MethodGet, "/api/v1/system/doctor", "Host checks for running devices"), "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []AdminCheck }, error) {
			return &struct{ Body []AdminCheck }{Body: svc.Doctor(ctx)}, nil
		})
	api.Register(s, op("system-export", http.MethodGet, "/api/v1/system/export", "Download an export without secrets (owner session signed in recently)"),
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			f, err := os.CreateTemp(svc.data, ".export-*.tar.gz")
			if err != nil {
				return nil, apiErr(err)
			}
			cleanup := func() { _ = f.Close(); _ = os.Remove(f.Name()) }
			if err := svc.Export(ctx, f); err != nil {
				cleanup()
				return nil, apiErr(err)
			}
			size, err := f.Seek(0, io.SeekCurrent)
			if err == nil {
				_, err = f.Seek(0, io.SeekStart)
			}
			if err != nil {
				cleanup()
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				defer cleanup()
				hc.SetHeader("Content-Type", "application/gzip")
				hc.SetHeader("Content-Length", strconv.FormatInt(size, 10))
				hc.SetHeader("Content-Disposition", `attachment; filename="popcan-export-`+svc.now().UTC().Format("20060102-1504")+`.tar.gz"`)
				hc.SetHeader("Cache-Control", "no-store")
				_, _ = io.CopyN(hc.BodyWriter(), f, size)
			}}, nil
		})
	api.Register(s, op("system-reset", http.MethodPost, "/api/v1/system/reset", "Erase every setting, secret and record and start over; backups and their keys stay (owner session signed in recently)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Confirm string `json:"confirm" maxLength:"16"`
			}
		},
		) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Reset(ctx, in.Body.Confirm))
		})
	api.Register(s, api.Scoped(op("system-licences", http.MethodGet, "/api/v1/system/licences", "The licence of Popcan and the Go modules built into it"), "settings.read"),
		func(_ context.Context, _ *struct{}) (*struct{ Body AdminLicences }, error) {
			return &struct{ Body AdminLicences }{Body: svc.Licences()}, nil
		})
	api.Register(s, op("agent-forget", http.MethodPost, "/api/v1/system/forget-agents", "Delete every agent chat, the agents' own data and skill run artifacts (owner session signed in recently)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Forgotten }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			f, err := svc.ForgetAgents(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body Forgotten }{Body: f}, nil
		})
}
