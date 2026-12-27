package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// operation makes an operation below /api/v1/server-apps that answers off while the part is off.
type operation func(id, method, path, summary, scope string) huma.Operation

func registerCopies(s *api.Server, svc CopyService, op operation, recent func(context.Context) error) {
	api.Register(s, op("server-apps-copies", http.MethodGet, "/{app}/copies", "The copies of the data of an app, and how often they are made", ScopeRead),
		func(ctx context.Context, in *AppPath) (*body[ServerAppCopies], error) {
			return answer(svc.Copies(ctx, in.App))
		})
	bring := op("server-apps-bring", http.MethodPost, "", "Bring every app whose data is not on its server back from its newest copy. Places of the lost server are used from then on, so that one has to be off (owner only, recent sign-in)", "")
	bring.Path = "/api/v1/server-apps-bring"
	api.Register(s, bring, func(ctx context.Context, _ *none) (*body[[]ServerApp], error) {
		if err := recent(ctx); err != nil {
			return nil, err
		}
		return answer(svc.BringAll(ctx))
	})
	api.Register(s, op("server-apps-copy", http.MethodPost, "/{app}/copies", "Copy the data of an app now. It goes on running", ScopeRun),
		func(ctx context.Context, in *AppPath) (*body[ServerJob], error) {
			return answer(svc.Copy(ctx, in.App, byOf(ctx)))
		})
	api.Register(s, op("server-apps-copy-plan", http.MethodPut, "/{app}/copies/plan", "Say how often an app is copied, how long copies stay and where (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppCopyPlan
		},
		) (*body[ServerAppCopies], error) {
			return answer(svc.SetCopyPlan(ctx, in.App, in.Body))
		})
	api.Register(s, op("server-apps-copy-delete", http.MethodDelete, "/{app}/copies/{id}", "Delete a copy for good (owner only, recent sign-in)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			ID string `path:"id" maxLength:"64"`
		},
		) (*none, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.DeleteCopy(ctx, in.App, in.ID); err != nil {
				return nil, errHTTP(err)
			}
			return nil, nil
		})
	api.Register(s, op("server-apps-restore", http.MethodPost, "/{app}/restore", "Put a copy back in place of the data of an app, with the version of then (owner only, recent sign-in)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppRestore
		},
		) (*body[ServerJob], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.Restore(ctx, in.App, in.Body, byOf(ctx)))
		})
}
