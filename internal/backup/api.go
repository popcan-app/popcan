package backup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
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
	case errors.Is(err, ErrNoArchive):
		return huma.Error409Conflict("the phone backup has no archive")
	case errors.Is(err, ErrKey):
		return huma.Error422UnprocessableEntity("the recovery key is missing or does not match")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, ErrArchive), errors.Is(err, ErrTooLarge):
		return huma.Error422UnprocessableEntity("the backup archive is damaged")
	case errors.Is(err, ErrNewer):
		return huma.Error422UnprocessableEntity("the backup was made by a newer Popcan")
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
	Schedule func(context.Context) string
	Keep     func(context.Context) int
	Window   func(context.Context) time.Duration
}

func Register(s *api.Server, svc *Service, signIns api.SignIns, cfg Settings) {
	owner := func(ctx context.Context) error {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
			return huma.Error403Forbidden("owner only")
		}
		return nil
	}
	api.Register(s, op("backups-status", http.MethodGet, "/api/v1/backups-status", "Schedule, totals, the last backup and a pending restore", "backups.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body BackupStatus }, error) {
			return &struct{ Body BackupStatus }{Body: svc.Status(ctx, cfg.Schedule(ctx), cfg.Keep(ctx))}, nil
		})
	api.Register(s, op("backups-list", http.MethodGet, "/api/v1/backups", "List backups, newest first", "backups.read"),
		func(ctx context.Context, in *struct {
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
	api.Register(s, op("backups-get", http.MethodGet, "/api/v1/backups/{id}", "Get a backup", "backups.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body BackupItem }, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-create", http.MethodPost, "/api/v1/backups", "Back up now", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body BackupItem }, error) {
			it, err := svc.Create(ctx, "manual")
			if err != nil {
				return nil, apiErr(err)
			}
			_, _ = svc.Prune(ctx, cfg.Keep(ctx))
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-delete", http.MethodDelete, "/api/v1/backups/{id}", "Delete a backup", "backups.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	api.Register(s, op("backups-download", http.MethodGet, "/api/v1/backups/{id}/archive", "Download a backup archive (owner session signed in recently; it holds the Stash key)", "backups.read"),
		func(ctx context.Context, in *idIn) (*huma.StreamResponse, error) {
			if err := api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()); err != nil {
				return nil, err
			}
			f, size, err := svc.Open(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			name := ".tar.gz"
			if it, _ := svc.Get(ctx, in.ID); it.Encrypted {
				name = ".tar.gz.pcbk"
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				defer f.Close()
				hc.SetHeader("Content-Type", "application/gzip")
				hc.SetHeader("Content-Length", strconv.FormatInt(size, 10))
				hc.SetHeader("Content-Disposition", `attachment; filename="popcan-`+in.ID+name+`"`)
				hc.SetHeader("Cache-Control", "no-store")
				_, _ = io.Copy(hc.BodyWriter(), f)
			}}, nil
		})
	api.Register(s, op("backups-restore", http.MethodPost, "/api/v1/backups/{id}/restore", "Start a restore in the background: the phone snapshot, or the whole server, staged until Popcan restarts (owner session signed in recently); progress and the result are in backups-status", "backups.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *RestoreRequest
		},
		) (*struct{ Body BackupRestoreState }, error) {
			if err := api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()); err != nil {
				return nil, err
			}
			var req RestoreRequest
			if in.Body != nil {
				req = *in.Body
			}
			r, err := svc.StartRestore(ctx, in.ID, req)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupRestoreState }{Body: r}, nil
		})
	api.Register(s, op("backups-pin", http.MethodPut, "/api/v1/backups/{id}/pin", "Pin or unpin a backup; pinned backups are never pruned or deleted", "backups.write"),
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
	api.Register(s, op("backups-key-create", http.MethodPost, "/api/v1/backups-key", "Encrypt new backup archives to a new key; the recovery key is shown once and never stored (owner session signed in recently)", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body BackupKeyCreated }, error) {
			if err := api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()); err != nil {
				return nil, err
			}
			k, err := svc.CreateKey(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupKeyCreated }{Body: k}, nil
		})
	api.Register(s, op("backups-key-delete", http.MethodDelete, "/api/v1/backups-key", "Stop encrypting new backup archives; archives already encrypted still need their recovery key (owner session signed in recently)", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeleteKey(ctx))
		})
	api.Register(s, op("backups-restore-cancel", http.MethodDelete, "/api/v1/backups-restore", "Cancel a staged restore", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.CancelRestore())
		})
}
