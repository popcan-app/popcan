package fixes

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const (
	scopeRead  = "devices.a11y"
	scopeWrite = "settings.write"
)

func owner(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("fixes of apps are changed in the owner's panel session")
	}
	return nil
}

func httpErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrFull):
		return huma.Error409Conflict(err.Error())
	}
	return api.Fail(err, "storage failure")
}

type fixesOut struct {
	Body struct {
		Fixes []Fix `json:"fixes"`
	}
}

func Register(s *api.Server, f *Service) {
	s.PrefixSchemas(reflect.TypeFor[Fix]().PkgPath(), "A11y")
	tags := []string{"Accessibility"}
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags}, scope)
	}
	api.Register(s, op("a11y-status", http.MethodGet, "/api/v1/a11y/status", "Whether the models for voice requests, guessed labels and recognised screens can be used, and where screen contents go", scopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Status }, error) {
			st, err := f.Status(ctx)
			if err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Status }{Body: st}, nil
		})
	api.Register(s, op("a11y-fixes", http.MethodGet, "/api/v1/a11y/fixes", "The owner's fixes of apps' screens, of one app or all", scopeRead),
		func(ctx context.Context, in *struct {
			Package string `query:"package" maxLength:"255" doc:"Only this app's"`
		},
		) (*fixesOut, error) {
			var fs []Fix
			var err error
			if in.Package != "" {
				fs, err = f.Of(ctx, in.Package)
			} else {
				fs, err = f.All(ctx)
			}
			if err != nil {
				return nil, httpErr(err)
			}
			out := &fixesOut{}
			out.Body.Fixes = fs
			return out, nil
		})
	api.Register(s, op("a11y-fix-add", http.MethodPost, "/api/v1/a11y/fixes", "Keep a fix of an app's screens: rename, hide, group, set a role or bind a voice command (owner only)", scopeWrite),
		func(ctx context.Context, in *struct{ Body Fix }) (*struct{ Body Fix }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			out, err := f.Add(ctx, in.Body)
			if err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Fix }{Body: out}, nil
		})
	api.Register(s, op("a11y-fix-delete", http.MethodDelete, "/api/v1/a11y/fixes/{id}", "Drop one fix (owner only)", scopeWrite),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return nil, httpErr(f.Delete(ctx, in.ID))
		})
	api.Register(s, op("a11y-fixes-delete", http.MethodDelete, "/api/v1/a11y/fixes", "Drop every fix of one app (owner only)", scopeWrite),
		func(ctx context.Context, in *struct {
			Package string `query:"package" required:"true" minLength:"1" maxLength:"255"`
		},
		) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return nil, httpErr(f.DeleteApp(ctx, in.Package))
		})
	api.Register(s, op("a11y-fixes-export", http.MethodGet, "/api/v1/a11y/fixes/export", "The fixes of one app as a file another owner can import", scopeRead),
		func(ctx context.Context, in *struct {
			Package string `query:"package" required:"true" minLength:"1" maxLength:"255"`
		},
		) (*struct{ Body Bundle }, error) {
			b, err := f.Export(ctx, in.Package)
			if err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Bundle }{Body: b}, nil
		})
	imp := op("a11y-fixes-import", http.MethodPost, "/api/v1/a11y/fixes/import", "Add the fixes of a file to its app (owner only)", scopeWrite)
	imp.MaxBodyBytes = maxBundle
	api.Register(s, imp,
		func(ctx context.Context, in *struct{ Body Bundle }) (*struct {
			Body struct {
				Added int `json:"added"`
			}
		}, error,
		) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			n, err := f.Import(ctx, in.Body)
			if err != nil {
				return nil, httpErr(err)
			}
			out := &struct {
				Body struct {
					Added int `json:"added"`
				}
			}{}
			out.Body.Added = n
			return out, nil
		})
	api.Register(s, op("a11y-guesses-forget", http.MethodDelete, "/api/v1/a11y/guesses", "Forget every guessed label, so the model is asked again (owner only)", scopeWrite),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return nil, httpErr(f.ForgetGuesses(ctx))
		})
}
