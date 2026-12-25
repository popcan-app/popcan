package backup

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Backups"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrBusy):
		return huma.Error409Conflict("another backup or restore is running")
	case errors.Is(err, ErrNotDone):
		return huma.Error409Conflict("the backup did not finish")
	case errors.Is(err, ErrPinned):
		return huma.Error409Conflict("the backup is pinned")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

type Settings struct {
	// Keep is how many copies of the phone made before updates stay.
	Keep   func(context.Context) int
	Window func(context.Context) time.Duration
}

func Register(s *api.Server, svc *Service, signIns api.SignIns, cfg Settings) {
	owner := func(ctx context.Context) error {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
			return huma.Error403Forbidden("owner only")
		}
		return nil
	}
	api.Register(s, op("backups-status", http.MethodGet, "/api/v1/backups-status", "The copies of the phone together, the next weekly one, and the last one put back", "backups.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body BackupStatus }, error) {
			return &struct{ Body BackupStatus }{Body: svc.Status(ctx, cfg.Keep(ctx))}, nil
		})
	api.Register(s, op("backups-list", http.MethodGet, "/api/v1/backups", "List the copies of the phone, newest first", "backups.read"),
		func(ctx context.Context, in *struct {
			Of     string `query:"of" enum:"phone" doc:"Popcan's own backups are in backups-own-list"`
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body BackupListResult }, error) {
			r, err := svc.List(ctx, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupListResult }{Body: r}, nil
		})
	api.Register(s, op("backups-get", http.MethodGet, "/api/v1/backups/{id}", "Get a copy of the phone", "backups.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body BackupItem }, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-create", http.MethodPost, "/api/v1/backups", "Start a copy of the phone in the background; its row in the list says how it goes. The phone stops for it, so only the owner's session may ask", "backups.write"),
		func(ctx context.Context, in *struct {
			Body *struct {
				Phone bool `json:"phone,omitempty" doc:"Has to be true"`
			}
		},
		) (*struct{ Body BackupItem }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			if in.Body == nil || !in.Body.Phone {
				return nil, apiErr(ErrInvalid)
			}
			it, err := svc.Start(ctx, func(ctx context.Context) { _, _ = svc.Prune(ctx, cfg.Keep(ctx)) })
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-delete", http.MethodDelete, "/api/v1/backups/{id}", "Delete a copy of the phone", "backups.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})

	api.Register(s, op("backups-restore", http.MethodPost, "/api/v1/backups/{id}/restore", "Put a copy of the phone back in the background (owner session signed in recently); the result is in backups-status", "backups.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *RestoreRequest
		},
		) (*struct{ Body BackupRestoreState }, error) {
			if err := api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()); err != nil {
				return nil, err
			}
			r, err := svc.StartRestore(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupRestoreState }{Body: r}, nil
		})
	api.Register(s, op("backups-pin", http.MethodPut, "/api/v1/backups/{id}/pin", "Pin or unpin a copy of the phone; pinned ones are never pruned or deleted", "backups.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Pinned bool `json:"pinned"`
			}
		},
		) (*struct{ Body BackupItem }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			it, err := svc.Pin(ctx, in.ID, in.Body.Pinned)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
}
