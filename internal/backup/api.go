package backup

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const tag = "Backups"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, "busy", "another backup or restore is running")
	case errors.Is(err, ErrNotDone):
		return huma.Error409Conflict("the backup did not finish")
	case errors.Is(err, ErrPinned):
		return huma.Error409Conflict("the backup is pinned")
	case errors.Is(err, engine.ErrNotFound), errors.Is(err, ErrKeyFile), errors.Is(err, engine.ErrCannotRun):
		return ownErr(err)
	case errors.Is(err, fleet.ErrHalf):
		return huma.Error409Conflict("the phone's data is not whole; restore a backup of the phone first")
	case errors.Is(err, fleet.ErrAway), errors.Is(err, wire.ErrAway):
		return api.Coded(http.StatusServiceUnavailable, "phone-away", "the phone's machine does not answer; the phone was not changed")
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

// Register has the operations of the phone's backups.
func Register(s *api.Server, svc *Popcan, signIns api.SignIns, window func(context.Context) time.Duration) {
	owner := func(ctx context.Context) error {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
			return huma.Error403Forbidden("owner only")
		}
		return nil
	}
	api.Register(s, op("backups-status", http.MethodGet, "/api/v1/backups-status", "The backups of the phone together, the next weekly one, the way back of a system update, and the last one put back", "backups.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body BackupStatus }, error) {
			return &struct{ Body BackupStatus }{Body: svc.PhoneStatus(ctx)}, nil
		})
	api.Register(s, op("backups-list", http.MethodGet, "/api/v1/backups", "List the backups of the phone, newest first; Popcan's own are in backups-own-list", "backups.read"),
		func(ctx context.Context, in *struct {
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body BackupListResult }, error) {
			r, err := svc.ListPhone(ctx, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupListResult }{Body: r}, nil
		})
	api.Register(s, op("backups-get", http.MethodGet, "/api/v1/backups/{id}", "Get a backup of the phone", "backups.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body BackupItem }, error) {
			it, err := svc.GetPhone(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-create", http.MethodPost, "/api/v1/backups", "Start a backup of the phone in the background; its row in the list says how it goes. The phone stops for it, so only the owner's session may ask", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body BackupItem }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			it, err := svc.StartPhone(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-delete", http.MethodDelete, "/api/v1/backups/{id}", "Delete a backup of the phone in every place, in the background", "backups.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeletePhone(ctx, in.ID))
		})

	api.Register(s, op("backups-restore", http.MethodPost, "/api/v1/backups/{id}/restore", "Put a backup of the phone back in the background, or its way back after a system update (owner session signed in recently); the result is in backups-status", "backups.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *struct {
				Place string `json:"place,omitempty" maxLength:"40" doc:"Where to take it from; absent for the nearest place that has it whole"`
			}
		},
		) (*struct{ Body BackupRestoreState }, error) {
			if err := api.RecentOwner(ctx, signIns, window(ctx), svc.s.now()); err != nil {
				return nil, err
			}
			place := ""
			if in.Body != nil {
				place = in.Body.Place
			}
			r, err := svc.RestorePhone(ctx, in.ID, place)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupRestoreState }{Body: r}, nil
		})
	api.Register(s, op("backups-arriving-empty", http.MethodPost, "/api/v1/backups-arriving/empty", "Begin with an empty phone instead of the one that came with a move and is not here yet (owner session). Its backup stays, and the phone stays off until it is turned on", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.BeginEmpty(ctx))
		})
	api.Register(s, op("backups-pin", http.MethodPut, "/api/v1/backups/{id}/pin", "Pin or unpin a backup of the phone; pinned ones never go", "backups.write"),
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
			it, err := svc.PinPhone(ctx, in.ID, in.Body.Pinned)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-phone-plan-get", http.MethodGet, "/api/v1/backups-phone-plan", "Where the phone is backed up to in service time, what is kept and how it is checked", "backups.read"),
		func(ctx context.Context, _ *none) (*ownBody[BackupPlan], error) { return answer(svc.PhonePlan(ctx)) })
	api.Register(s, op("backups-phone-plan-put", http.MethodPut, "/api/v1/backups-phone-plan", "Change the plan of the phone; this server is always one of its places (owner session)", "backups.write"),
		func(ctx context.Context, in *struct{ Body BackupPlanChange }) (*ownBody[BackupPlan], error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return answer(svc.SetPhonePlan(ctx, in.Body))
		})
}
