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
			return answer(svc.LookForVersions(ctx, in.App, byOf(ctx)))
		})
	api.Register(s, op("server-apps-versions-alone", http.MethodPut, "/{app}/versions/alone", "Let an app update by itself at night, or stop that (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body struct {
				Alone bool `json:"alone"`
			}
		},
		) (*body[ServerAppVersions], error) {
			return answer(svc.UpdateAlone(ctx, in.App, in.Body.Alone, byOf(ctx)))
		})
	api.Register(s, op("server-apps-update", http.MethodPost, "/{app}/update", "Copy the data of an app and go to the newer versions that were looked at. A version that does not get well goes back by itself (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppUpdate
		},
		) (*body[ServerJob], error) {
			return answer(svc.Update(ctx, in.App, in.Body, byOf(ctx)))
		})
	api.Register(s, op("server-apps-update-ask", http.MethodPost, "/{app}/update/ask", "Ask the owner for the newer versions that were looked at. Nothing that runs changes", ScopeDraft),
		func(ctx context.Context, in *struct {
			AppPath
			Body struct {
				Plan string `json:"plan" minLength:"64" maxLength:"64" doc:"The hash of the plan that was looked at"`
			}
		},
		) (*body[ServerAppVersions], error) {
			return answer(svc.AskUpdate(ctx, in.App, in.Body.Plan, byOf(ctx)))
		})
}
