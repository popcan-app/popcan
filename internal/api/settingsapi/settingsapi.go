package settingsapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/settings"
)

// Recent answers an error unless the owner signed in recently.
type Recent func(ctx context.Context) error

func mayChange(ctx context.Context, st *settings.Store, recent Recent, key string, value func(settings.Def) string) error {
	for _, d := range st.Defs() {
		if d.Key != key || !d.Owner {
			continue
		}
		if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
			return huma.Error403Forbidden("only the owner can change this setting")
		}
		if d.Fresh != nil && d.Fresh(value(d)) {
			return recent(ctx)
		}
	}
	return nil
}

type Setting struct {
	settings.Def
	Value   string `json:"value"`
	IsSet   bool   `json:"isSet"`
	Changed int64  `json:"changed,omitempty" doc:"When it got its value; absent while it has its default"`
}

func Register(s *api.Server, st *settings.Store, recent Recent) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "settings-list", Method: http.MethodGet, Path: "/api/v1/settings", Summary: "List settings", Tags: []string{"Settings"}}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Setting }, error) {
			defs := st.Defs()
			out, changed := make([]Setting, 0, len(defs)), st.Changed(ctx)
			for _, d := range defs {
				v := st.Get(ctx, d.Key)
				it := Setting{Def: d, Value: v, IsSet: v != "", Changed: changed[d.Key]}
				if d.Secret {
					it.Value = ""
				}
				out = append(out, it)
			}
			return &struct{ Body []Setting }{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "settings-put", Method: http.MethodPut, Path: "/api/v1/settings/{key}", Summary: "Change a setting", Tags: []string{"Settings"}}, "settings.write"),
		func(ctx context.Context, in *struct {
			Key  string `path:"key" maxLength:"100"`
			Body struct {
				Value string `json:"value" maxLength:"4096"`
			}
		},
		) (*struct{}, error) {
			if err := mayChange(ctx, st, recent, in.Key, func(settings.Def) string { return in.Body.Value }); err != nil {
				return nil, err
			}
			err := st.Set(ctx, in.Key, in.Body.Value)
			switch {
			case errors.Is(err, settings.ErrUnknown):
				return nil, huma.Error404NotFound("unknown setting")
			case errors.Is(err, settings.ErrInvalid):
				return nil, huma.Error422UnprocessableEntity("invalid value")
			}
			return &struct{}{}, api.Err(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "settings-reset", Method: http.MethodDelete, Path: "/api/v1/settings/{key}", Summary: "Reset a setting to its default", Tags: []string{"Settings"}}, "settings.write"),
		func(ctx context.Context, in *struct {
			Key string `path:"key" maxLength:"100"`
		},
		) (*struct{}, error) {
			if err := mayChange(ctx, st, recent, in.Key, func(d settings.Def) string { return d.Default }); err != nil {
				return nil, err
			}
			if err := st.Reset(ctx, in.Key); errors.Is(err, settings.ErrUnknown) {
				return nil, huma.Error404NotFound("unknown setting")
			} else if err != nil {
				return nil, api.Err(err)
			}
			return &struct{}{}, nil
		})
}
