package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func registerShared(s *api.Server, svc SharedService, op operation, recent func(context.Context) error) {
	at := func(id, method, path, summary string) huma.Operation {
		o := op(id, method, "", summary, "")
		o.Path = "/api/v1/server-shared" + path
		return o
	}
	api.Register(s, at("server-shared-list", http.MethodGet, "", "The shared folders of each server: how much they hold, whether they are copied, and the copies (owner only)"),
		func(ctx context.Context, _ *none) (*body[[]ServerShared], error) { return answer(svc.Shared(ctx)) })
	api.Register(s, at("server-shared-plan", http.MethodPut, "/plan", "Say whether the shared folders of a server are copied, how long copies stay and where (owner only)"),
		func(ctx context.Context, in *struct{ Body ServerSharedPlan }) (*body[[]ServerShared], error) {
			return answer(svc.SetSharedPlan(ctx, in.Body))
		})
	api.Register(s, at("server-shared-copy", http.MethodPost, "/copies", "Copy the shared folders of a server now. No app stops for it (owner only)"),
		func(ctx context.Context, in *struct{ Body ServerSharedAt }) (*body[ServerSharedJob], error) {
			return answer(svc.CopyShared(ctx, in.Body.Machine, CopyByHand, byOf(ctx)))
		})
	api.Register(s, at("server-shared-delete", http.MethodDelete, "/copies/{id}", "Delete a copy of shared folders for good (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			ID      string `path:"id" maxLength:"64"`
			Machine string `query:"machine" maxLength:"40"`
		},
		) (*none, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.DeleteShared(ctx, in.Machine, in.ID); err != nil {
				return nil, errHTTP(err)
			}
			return nil, nil
		})
	api.Register(s, at("server-shared-restore", http.MethodPost, "/restore", "Put a copy of shared folders beside what is there, or over it (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct{ Body ServerSharedRestore }) (*body[ServerSharedJob], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.RestoreShared(ctx, in.Body, byOf(ctx)))
		})
}
