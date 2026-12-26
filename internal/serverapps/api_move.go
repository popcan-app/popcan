package serverapps

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
)

func registerMoves(s *api.Server, svc MoveService, op operation, recent func(context.Context) error) {
	api.Register(s, op("server-apps-targets", http.MethodGet, "/{app}/targets", "The machines an app can move to, how long that takes and what speaks against it (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[[]ServerAppTarget], error) {
			return answer(svc.Targets(ctx, in.App))
		})
	api.Register(s, op("server-apps-move", http.MethodPost, "/{app}/move", "Move an app with its data to another machine. It runs until the last part goes over (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppMove
		},
		) (*body[ServerJob], error) {
			return answer(svc.Move(ctx, in.App, in.Body, byOf(ctx)))
		})
	api.Register(s, op("server-apps-back", http.MethodPost, "/{app}/back", "Take the way back of the last move or update that is still open (owner only, recent sign-in)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerJob], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.GoBack(ctx, in.App, byOf(ctx)))
		})
}
