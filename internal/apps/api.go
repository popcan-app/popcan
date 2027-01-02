package apps

import (
	"cmp"
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

func apiErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, apphistory.ErrInvalid), errors.Is(err, apphistory.ErrCursor), errors.Is(err, apppolicy.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Apps"}}, scope)
}

type AppPath struct {
	App string `path:"app" maxLength:"260" doc:"The package, with @user for a copy in an Android profile"`
}

func (p AppPath) target() (string, error) {
	pkg, user, ok := deviceapi.ParseAppTarget(p.App)
	if !ok {
		return "", huma.Error422UnprocessableEntity("not an app")
	}
	return deviceapi.FormatAppTarget(pkg, user), nil
}

func owner(ctx context.Context) bool {
	p, ok := api.PrincipalFrom(ctx)
	return ok && p.Kind == "owner"
}

func readsInbox(ctx context.Context) bool {
	p, ok := api.PrincipalFrom(ctx)
	return ok && p.Can("inbox.read")
}

type AppHistoryPage struct {
	Items []apphistory.AppEvent `json:"items"`
	Next  string                `json:"next,omitempty"`
}

type AppRules struct {
	App   string         `json:"app"`
	Rules []asks.AppRule `json:"rules" doc:"One for each of open, send, pay and delete"`
}

func (s *Service) rules(ctx context.Context, app string) (*struct{ Body AppRules }, error) {
	rs, err := s.o.Rules(ctx, app)
	if err != nil {
		return nil, apiErr(err)
	}
	return &struct{ Body AppRules }{AppRules{app, rs}}, nil
}

func Register(a *api.Server, s *Service) {
	api.Register(a, op("apps-overview", http.MethodGet, "/api/v1/apps/workspaces", "Every app with who uses it, what it waits for and what is new", "devices.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AppOverview }, error) {
			out, err := s.Overview(ctx, readsInbox(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body AppOverview }{out}, nil
		})
	a.Mux.Handle("GET /api/v1/apps/events", a.Raw("devices.read", s.stream))
	api.Register(a, op("apps-get", http.MethodGet, "/api/v1/apps/workspaces/{app}", "One app: what the list shows and where it came from", "devices.read"),
		func(ctx context.Context, in *AppPath) (*struct{ Body AppDetail }, error) {
			app, err := in.target()
			if err != nil {
				return nil, err
			}
			out, err := s.Get(ctx, app, readsInbox(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body AppDetail }{out}, nil
		})
	api.Register(a, op("apps-closed-forget", http.MethodDelete, "/api/v1/apps/workspaces/{app}/closed", "Forget that an app ended right after its start", "devices.write"),
		func(_ context.Context, in *AppPath) (*struct{}, error) {
			app, err := in.target()
			if err != nil {
				return nil, err
			}
			s.Forget(app)
			return nil, nil
		})
	api.Register(a, op("apps-history", http.MethodGet, "/api/v1/apps/workspaces/{app}/history", "Who used or changed an app and when, newest first", "devices.read"),
		func(ctx context.Context, in *struct {
			AppPath
			Page  string `query:"page" maxLength:"80"`
			Limit int    `query:"limit" minimum:"1" maximum:"100" default:"30"`
		},
		) (*struct{ Body AppHistoryPage }, error) {
			if !owner(ctx) {
				return nil, huma.Error403Forbidden("only the owner's own session can read the history of an app")
			}
			app, err := in.target()
			if err != nil {
				return nil, err
			}
			items, next, err := s.o.History.List(ctx, app, in.Page, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body AppHistoryPage }{AppHistoryPage{items, next}}, nil
		})
	api.Register(a, op("apps-rules", http.MethodGet, "/api/v1/apps/workspaces/{app}/rules", "What agents may do in an app, and how far Popcan can enforce it", "devices.read"),
		func(ctx context.Context, in *AppPath) (*struct{ Body AppRules }, error) {
			app, err := in.target()
			if err != nil {
				return nil, err
			}
			return s.rules(ctx, app)
		})
	api.Register(a, op("apps-rules-set", http.MethodPut, "/api/v1/apps/workspaces/{app}/rules", "Change what agents may do in an app", "devices.write"),
		func(ctx context.Context, in *struct {
			AppPath
			Body struct {
				Act   asks.Act   `json:"act" enum:"open,send,pay,delete"`
				Level asks.Level `json:"level" enum:",allow,ask,never" doc:"Empty follows the server's settings again"`
			}
		},
		) (*struct{ Body AppRules }, error) {
			if !owner(ctx) {
				return nil, huma.Error403Forbidden("only the owner's own session can change what agents may do")
			}
			app, err := in.target()
			if err != nil {
				return nil, err
			}
			if err := s.o.Policy.Set(ctx, app, apppolicy.Rules{in.Body.Act: in.Body.Level}); err != nil {
				return nil, apiErr(err)
			}
			_ = s.o.History.Record(ctx, app, apphistory.Rules, apphistory.Who{Kind: apphistory.KindOwner, Actor: apphistory.KindOwner}, string(in.Body.Act)+"-"+cmp.Or(string(in.Body.Level), "default"))
			s.Changed()
			return s.rules(ctx, app)
		})
	api.Register(a, op("apps-updates-list", http.MethodGet, "/api/v1/apps/updates/list", "Updates with what is new in them and how their installs go", "devices.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AppUpdates }, error) {
			out, err := s.UpdateList(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body AppUpdates }{out}, nil
		})
}
