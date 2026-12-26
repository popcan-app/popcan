package serverapps

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
)

func registerUpdates(s *api.Server, svc UpdateService, op operation) {
	api.Register(s, op("server-apps-versions", http.MethodGet, "/{app}/versions", "What the last look found that is newer than an app", ScopeRead),
		func(ctx context.Context, in *AppPath) (*body[ServerAppVersions], error) {
			return answer(svc.Versions(ctx, in.App))
		})
	api.Register(s, op("server-apps-versions-look", http.MethodPost, "/{app}/versions/look", "Ask the registries for newer versions of an app now. Nothing is fetched", ScopeDraft),
		func(ctx context.Context, in *AppPath) (*body[ServerAppVersions], error) {
			return answer(svc.LookForVersions(ctx, in.App))
		})
	api.Register(s, op("server-apps-update", http.MethodPost, "/{app}/update", "Copy the data of an app and go to the newer versions that were looked at. A version that does not get well goes back by itself", ScopeRun),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppUpdate
		},
		) (*body[ServerJob], error) {
			by := byOf(ctx)
			if !by.Owner && in.Body.Yes {
				return nil, api.OwnerOnly(ctx)
			}
			return answer(svc.Update(ctx, in.App, in.Body, by))
		})
}
