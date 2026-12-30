package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const CodeNoPlace = "place"

type awayPath struct {
	ID string `path:"id" maxLength:"40"`
}

func registerAway(s *api.Server, svc AwayService, op operation, recent func(context.Context) error) {
	api.Register(s, op("server-apps-put-away-look", http.MethodGet, "/{app}/put-away", "What putting an app away would do now, and why it may not work (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppAwayLook], error) {
			return answer(svc.LookAway(ctx, in.App))
		})
	api.Register(s, op("server-apps-put-away", http.MethodPost, "/{app}/put-away", "Remove an app and keep a last copy of it. The copy is put back once beside the app before anything goes. Shared folders are not touched (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppPutAway
		},
		) (*body[ServerJob], error) {
			return answer(svc.PutAway(ctx, in.App, in.Body, byOf(ctx)))
		})
	away := func(id, method, path, summary string) huma.Operation {
		o := op(id, method, "", summary+" (owner only)", "")
		o.Path = "/api/v1/server-apps-away" + path
		return o
	}
	api.Register(s, away("server-apps-away-list", http.MethodGet, "", "The apps that were put away, the last one first"),
		func(ctx context.Context, _ *none) (*body[[]ServerAppAway], error) { return answer(svc.Away(ctx)) })
	api.Register(s, away("server-apps-away-get", http.MethodGet, "/{id}", "One app that was put away, with its copies"),
		func(ctx context.Context, in *awayPath) (*body[ServerAppAwayDetail], error) {
			return answer(svc.GetAway(ctx, in.ID))
		})
	api.Register(s, away("server-apps-away-keep", http.MethodPut, "/{id}/keep", "Say how long an app that was put away stays from now on"),
		func(ctx context.Context, in *struct {
			awayPath
			Body ServerAppKeepAway
		},
		) (*body[ServerAppAway], error) {
			return answer(svc.KeepAway(ctx, in.ID, in.Body.Days, byOf(ctx)))
		})
	api.Register(s, away("server-apps-away-bring", http.MethodPost, "/{id}/bring", "Bring an app back with its data, settings, files and passwords. 409 with the code there while another app has its name"),
		func(ctx context.Context, in *struct {
			awayPath
			Body ServerAppBringAway
		},
		) (*body[ServerJob], error) {
			return answer(svc.BringAway(ctx, in.ID, in.Body, byOf(ctx)))
		})
	api.Register(s, away("server-apps-away-delete", http.MethodDelete, "/{id}", "Delete an app that was put away for good, with all its copies and passwords; needs a recent sign-in"),
		func(ctx context.Context, in *awayPath) (*none, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.DeleteAway(ctx, in.ID, byOf(ctx)); err != nil {
				return nil, errHTTP(err)
			}
			return nil, nil
		})
}
