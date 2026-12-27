package appstore

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/storepics"
)

func apiErr(err error) error {
	if r, ok := away(err); ok {
		return huma.Error503ServiceUnavailable("the source is not available: " + string(r))
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNoSource), errors.Is(err, catalogue.ErrNotFound), errors.Is(err, catalogue.ErrNoReviews):
		return huma.Error404NotFound("not found")
	case errors.Is(err, catalogue.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, ErrInstalled):
		return huma.Error409Conflict("this version is installed already")
	case errors.Is(err, ErrVersion):
		return huma.Error409Conflict("this version cannot be installed")
	}
	return appinstall.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Apps"}}, scope)
}

type SourcePath struct {
	Source string `path:"source" maxLength:"64"`
}

func Register(s *api.Server, svc *Service, names func(ctx context.Context, token string) string) {
	s.PrefixSchemas(reflect.TypeFor[catalogue.App]().PkgPath(), "Catalogue")
	api.Register(s, op("apps-store-sources", http.MethodGet, "/api/v1/apps/store", "Places apps can be installed from, and why one cannot be used now", "devices.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []catalogue.Info }, error) {
			out, err := svc.Sources(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []catalogue.Info }{out}, nil
		})
	api.Register(s, op("apps-store-search", http.MethodGet, "/api/v1/apps/store/{source}/search", "Find apps by name, package or a link to a store page", "devices.read"),
		func(ctx context.Context, in *struct {
			SourcePath
			Q     string `query:"q" maxLength:"200" doc:"Empty lists what the source recommends or updated last"`
			Page  string `query:"page" maxLength:"512"`
			Limit int    `query:"limit" minimum:"1" maximum:"50" default:"20"`
		},
		) (*struct{ Body StorePage }, error) {
			out, err := svc.Search(ctx, in.Source, catalogue.Query{Text: in.Q, Page: in.Page, Size: in.Limit})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StorePage }{out}, nil
		})
	type AppPath struct {
		SourcePath
		ID string `query:"id" required:"true" minLength:"1" maxLength:"320"`
	}
	api.Register(s, op("apps-store-app", http.MethodGet, "/api/v1/apps/store/{source}/app", "The store page of an app", "devices.read"),
		func(ctx context.Context, in *AppPath) (*struct{ Body StoreAppPage }, error) {
			out, err := svc.App(ctx, in.Source, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StoreAppPage }{out}, nil
		})
	api.Register(s, op("apps-store-reviews", http.MethodGet, "/api/v1/apps/store/{source}/reviews", "Reviews of an app, for a source that has them", "devices.read"),
		func(ctx context.Context, in *struct {
			AppPath
			Page string `query:"page" maxLength:"512"`
		},
		) (*struct{ Body StoreReviews }, error) {
			out, err := svc.Reviews(ctx, in.Source, in.ID, in.Page)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StoreReviews }{out}, nil
		})
	api.Register(s, op("apps-store-install", http.MethodPost, "/api/v1/apps/store/{source}/install", "Install an app, or a newer version of it, from a source", "devices.write"),
		func(ctx context.Context, in *struct {
			SourcePath
			Body struct {
				ID          string            `json:"id" minLength:"1" maxLength:"320"`
				VersionCode int64             `json:"versionCode,omitempty" minimum:"0" doc:"0 is the version the source suggests"`
				Permissions map[string]string `json:"permissions,omitempty" maxProperties:"12" doc:"For a new app only: a level (allow, use, ask, deny) per permission group, for the main phone"`
				Users       []int             `json:"users,omitempty" maxItems:"16" doc:"The Android profiles that get it, 0 for the main phone, which is the default; only Google Play can leave the main phone out"`
			}
		},
		) (*struct{ Body appinstall.AppJob }, error) {
			by := appinstall.Caller(ctx, names)
			how := appinstall.How{Permissions: in.Body.Permissions, Users: in.Body.Users, Held: by.Kind != apphistory.KindOwner}
			j, err := svc.Install(ctx, in.Source, in.Body.ID, in.Body.VersionCode, by, how)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body appinstall.AppJob }{j}, nil
		})
	s.Mux.Handle("GET /api/v1/apps/pictures/{ref}", s.Raw("devices.read", svc.serve))
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	side := storepics.Small
	if r.URL.Query().Get("size") == "large" {
		side = storepics.Large
	}
	p, err := s.o.Pictures.Get(r.Context(), r.PathValue("ref"), side)
	switch {
	case errors.Is(err, storepics.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, "the picture is not available", http.StatusBadGateway)
		return
	}
	h := w.Header()
	h.Set("Content-Type", p.Type)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Disposition", "inline")
	h.Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(p.Data))
}
