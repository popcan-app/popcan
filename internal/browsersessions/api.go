package browsersessions

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api"
)

var problems = map[error]struct {
	status int
	code   string
}{
	ErrUnknown: {http.StatusNotFound, "unknown"}, ErrInUse: {http.StatusConflict, "in-use"}, ErrName: {http.StatusConflict, "name-taken"},
	ErrPhone: {http.StatusServiceUnavailable, "phone-off"}, ErrOld: {http.StatusConflict, "phone-old"},
	agenttools.ErrInvalid: {http.StatusUnprocessableEntity, "invalid"},
}

func apiErr(err error) error {
	for known, p := range problems {
		if errors.Is(err, known) {
			return api.Coded(p.status, p.code, known.Error())
		}
	}
	return api.Err(err)
}

func Register(s *api.Server, svc *Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/browser-sessions" + path, Summary: summary + " (owner only)", Tags: []string{"Browser sessions"}}
	}
	type out struct{ Body BrowserSessions }
	list := func(ctx context.Context) (*out, error) {
		l, err := svc.List(ctx)
		return &out{l}, apiErr(err)
	}
	type named struct {
		ID string `path:"id" maxLength:"64"`
	}
	api.Register(s, op("browser-sessions-list", http.MethodGet, "", "The shared session of the phone's browser and the separate ones"),
		func(ctx context.Context, _ *struct{}) (*out, error) { return list(ctx) })
	api.Register(s, op("browser-sessions-keep", http.MethodPut, "/{id}/keep", "Choose how long a separate session is kept; no agent changes it afterwards"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Always bool `json:"always,omitempty"`
				Days   int  `json:"days,omitempty" minimum:"0" maximum:"365" doc:"Days without use, when not always"`
			}
		},
		) (*out, error) {
			keep := agenttools.Keep(in.Body.Days)
			if in.Body.Always {
				keep = agenttools.KeepAlways
			}
			if err := svc.Keep(ctx, in.ID, keep); err != nil {
				return nil, apiErr(err)
			}
			return list(ctx)
		})
	api.Register(s, op("browser-sessions-clear", http.MethodPost, "/{id}/clear", "Sign a session out of one site, or of all of them with their data"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Site string `json:"site,omitempty" maxLength:"253" doc:"One host of sites; without it everything goes"`
			}
		},
		) (*out, error) {
			if err := svc.Clear(ctx, in.ID, in.Body.Site); err != nil {
				return nil, apiErr(err)
			}
			return list(ctx)
		})
	api.Register(s, op("browser-sessions-show", http.MethodPost, "/{id}/show", "Open an empty page of a session on the phone's screen"),
		func(ctx context.Context, in *named) (*struct{}, error) { return nil, apiErr(svc.Show(ctx, in.ID)) })
	api.Register(s, op("browser-sessions-remove", http.MethodDelete, "/{id}", "Remove a separate session with its sign-ins, once the phone is on"),
		func(ctx context.Context, in *named) (*out, error) {
			if err := svc.Remove(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			return list(ctx)
		})
	api.Register(s, op("browser-sessions-remove-unused", http.MethodPost, "/remove-unused", "Remove the separate sessions that no run or chat uses, with their pages, but those kept for good and the one on the screen"),
		func(ctx context.Context, _ *struct{}) (*out, error) {
			if _, err := svc.RemoveUnused(ctx); err != nil {
				return nil, apiErr(err)
			}
			return list(ctx)
		})
}
