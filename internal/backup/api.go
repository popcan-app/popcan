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
	case errors.Is(err, ErrKeyHidden):
		return huma.Error404NotFound("the backup key is not on this server")
	case errors.Is(err, ErrKeyFile):
		return huma.Error409Conflict("the backup key on this server cannot be read")
	case errors.Is(err, ErrKeyLimit):
		return huma.Error409Conflict("too many backup keys on this server; remove an old one first")
	case errors.Is(err, ErrKey):
		return huma.Error422UnprocessableEntity("the recovery key is missing or does not match")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, ErrArchive), errors.Is(err, ErrTooLarge):
		return huma.Error422UnprocessableEntity("the backup archive is damaged")
	case errors.Is(err, ErrNewer):
		return huma.Error422UnprocessableEntity("the backup was made by a newer Popcan")
	case errors.Is(err, ErrOlder):
		return huma.Error422UnprocessableEntity("the backup was made by an older Popcan")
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
	Keep     func(context.Context) Keep
	// SavedKey is the id of the key the owner has saved, SaveKey notes it.
	SavedKey func(context.Context) string
	SaveKey  func(ctx context.Context, id string) error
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
			st := svc.Status(ctx, cfg.Schedule(ctx), cfg.Keep(ctx))
			if cfg.SavedKey != nil {
				saved := cfg.SavedKey(ctx)
				for i := range st.Keys {
					st.Keys[i].Saved = st.Keys[i].ID == saved
				}
			}
			return &struct{ Body BackupStatus }{Body: st}, nil
		})
	api.Register(s, op("backups-list", http.MethodGet, "/api/v1/backups", "List backups, newest first", "backups.read"),
		func(ctx context.Context, in *struct {
			Of     string `query:"of" enum:"server,phone" doc:"Only backups of the server, or only copies of the phone"`
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body BackupListResult }, error) {
			of := OfAll
			switch in.Of {
			case "server":
				of = OfServer
			case "phone":
				of = OfPhone
			}
			r, err := svc.List(ctx, of, in.Cursor, in.Limit)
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
	api.Register(s, op("backups-create", http.MethodPost, "/api/v1/backups", "Start a backup of the server, or a copy of the phone, in the background; its row in the list says how it goes. The phone stops for its copy, which only the owner's session may ask for", "backups.write"),
		func(ctx context.Context, in *struct {
			Body *struct {
				Phone bool `json:"phone,omitempty" doc:"Copy the phone instead of the server"`
			}
		},
		) (*struct{ Body BackupItem }, error) {
			phone := in.Body != nil && in.Body.Phone
			if phone {
				if err := owner(ctx); err != nil {
					return nil, err
				}
			}
			it, err := svc.Start(ctx, phone, func(ctx context.Context) { _, _ = svc.Prune(ctx, cfg.Keep(ctx)) })
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body BackupItem }{Body: it}, nil
		})
	api.Register(s, op("backups-delete", http.MethodDelete, "/api/v1/backups/{id}", "Delete a backup", "backups.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	api.Register(s, op("backups-download", http.MethodGet, "/api/v1/backups/{id}/archive", "Download an encrypted backup archive (owner session signed in recently)", "backups.read"),
		func(ctx context.Context, in *idIn) (*huma.StreamResponse, error) {
			if err := api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()); err != nil {
				return nil, err
			}
			f, size, err := svc.Open(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				defer f.Close()
				hc.SetHeader("Content-Type", "application/octet-stream")
				hc.SetHeader("Content-Length", strconv.FormatInt(size, 10))
				hc.SetHeader("Content-Disposition", `attachment; filename="`+downloadPrefix+in.ID+downloadSuffix+`"`)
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
	recent := func(ctx context.Context) error { return api.RecentOwner(ctx, signIns, cfg.Window(ctx), svc.now()) }
	type shown struct {
		CacheControl string `header:"Cache-Control"`
		Body         BackupKeyShown
	}
	show := func(k BackupKeyShown, err error) (*shown, error) {
		if err != nil {
			return nil, apiErr(err)
		}
		return &shown{CacheControl: "no-store", Body: k}, nil
	}
	api.Register(s, op("backups-key-create", http.MethodPost, "/api/v1/backups-key", "Make a new backup key for new backups; older keys stay (owner session signed in recently)", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*shown, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return show(svc.CreateKey())
		})
	api.Register(s, op("backups-key-show", http.MethodPost, "/api/v1/backups-key/{key}/show", "Show a backup key that is on this server (owner session signed in recently)", "backups.write"),
		func(ctx context.Context, in *struct {
			Key string `path:"key" maxLength:"40"`
		},
		) (*shown, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return show(svc.ShowKey(in.Key))
		})
	api.Register(s, op("backups-key-check", http.MethodPost, "/api/v1/backups-key-check", "Say whether a saved backup key is complete and which backups it opens (owner session signed in recently)", "backups.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				RecoveryKey string `json:"recoveryKey" maxLength:"256"`
			}
		},
		) (*struct{ Body BackupKeyCheck }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			c, err := svc.CheckKey(ctx, in.Body.RecoveryKey)
			if err != nil {
				return nil, apiErr(err)
			}
			if c.Current && cfg.SaveKey != nil {
				if err := cfg.SaveKey(ctx, c.KeyID); err != nil {
					return nil, apiErr(err)
				}
			}
			return &struct{ Body BackupKeyCheck }{Body: c}, nil
		})
	api.Register(s, op("backups-key-hide", http.MethodPost, "/api/v1/backups-key/{key}/hide", "Remove a backup key from this server for good, after the owner entered the whole saved key; new backups stay encrypted (owner session signed in recently)", "backups.write"),
		func(ctx context.Context, in *struct {
			Key  string `path:"key" maxLength:"40"`
			Body struct {
				RecoveryKey string `json:"recoveryKey" maxLength:"256"`
			}
		},
		) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.HideKey(in.Key, in.Body.RecoveryKey))
		})
	api.Register(s, op("backups-restore-cancel", http.MethodDelete, "/api/v1/backups-restore", "Cancel a staged restore", "backups.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.CancelRestore())
		})
}
