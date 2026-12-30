package backup

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
)

func ownErr(err error) error {
	var field *places.Wrong
	switch {
	case err == nil:
		return nil
	case errors.As(err, &field):
		return huma.Error422UnprocessableEntity("this cannot be used", &huma.ErrorDetail{Location: "body." + field.Field, Message: "this cannot be used"})
	case errors.Is(err, ErrNotFound), errors.Is(err, places.ErrNotFound), errors.Is(err, engine.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrNotBuilt), errors.Is(err, places.ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, "not-built", "this version of Popcan cannot do this yet")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, "busy", "other work on the backups is going on")
	case errors.Is(err, ErrNotDone):
		return api.Coded(http.StatusConflict, "not-done", "the backup did not finish")
	case errors.Is(err, ErrPinned):
		return api.Coded(http.StatusConflict, "pinned", "the backup is kept for good")
	case errors.Is(err, places.ErrDuplicate):
		return api.Coded(http.StatusConflict, "duplicate", "this place is already in the list")
	case errors.Is(err, places.ErrLimit):
		return api.Coded(http.StatusConflict, "limit", "there are too many places")
	case errors.Is(err, ErrInvalid), errors.Is(err, places.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	}
	if t := TroubleOf(err); t != TroubleFailed {
		return api.Coded(http.StatusConflict, string(t), "this does not work now")
	}
	return api.Err(err)
}

type ownBody[T any] struct{ Body T }

func answer[T any](v T, err error) (*ownBody[T], error) {
	if err != nil {
		return nil, ownErr(err)
	}
	return &ownBody[T]{v}, nil
}

type none struct{}

type placeIn struct {
	ID string `path:"id" maxLength:"40"`
}

type keyIn struct{ Body BackupKeyTyped }

// RegisterOwn has the operations of Popcan's own backup, its places, plan and key.
func RegisterOwn(s *api.Server, own Own, signIns api.SignIns, window func(context.Context) time.Duration, now func() time.Time) {
	anyone := func(context.Context) error { return nil }
	owner := api.OwnerOnly
	recent := func(ctx context.Context) error { return api.RecentOwner(ctx, signIns, window(ctx), now()) }
	const read, write = "backups.read", "backups.write"

	route(s, op("backups-own-status", http.MethodGet, "/api/v1/backups-own/status", "How Popcan's own backups stand, the work going on, the last restore", read), anyone,
		func(ctx context.Context, _ *none) (*ownBody[OwnBackupStatus], error) { return answer(own.Status(ctx)) })
	route(s, op("backups-own-list", http.MethodGet, "/api/v1/backups-own", "List Popcan's own backups, newest first", read), anyone,
		func(ctx context.Context, in *struct {
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*ownBody[OwnBackups], error) {
			return answer(own.List(ctx, in.Cursor, in.Limit))
		})
	route(s, op("backups-own-get", http.MethodGet, "/api/v1/backups-own/items/{id}", "Get one of Popcan's own backups", read), anyone,
		func(ctx context.Context, in *idIn) (*ownBody[OwnBackup], error) { return answer(own.Get(ctx, in.ID)) })
	route(s, op("backups-own-create", http.MethodPost, "/api/v1/backups-own", "Start a backup of Popcan in the background", write), anyone,
		func(ctx context.Context, _ *none) (*ownBody[OwnBackup], error) { return answer(own.Create(ctx)) })
	route(s, op("backups-own-pin", http.MethodPut, "/api/v1/backups-own/items/{id}/pin", "Keep a backup for good, or no longer (owner session)", write), owner,
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Pinned bool `json:"pinned"`
			}
		},
		) (*ownBody[OwnBackup], error) {
			return answer(own.Pin(ctx, in.ID, in.Body.Pinned))
		})
	route(s, op("backups-own-delete", http.MethodDelete, "/api/v1/backups-own/items/{id}", "Delete a backup in every place, in the background (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *idIn) (*ownBody[OwnBackup], error) {
			return answer(own.Delete(ctx, in.ID))
		})
	route(s, op("backups-own-restore", http.MethodPost, "/api/v1/backups-own/items/{id}/restore", "Prepare a restore of Popcan in the background; it takes effect when Popcan restarts (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *struct {
				Place string `json:"place,omitempty" maxLength:"40" doc:"Where to take it from; absent for the nearest place that has it whole"`
			}
		},
		) (*ownBody[OwnRestoring], error) {
			place := ""
			if in.Body != nil {
				place = in.Body.Place
			}
			return answer(own.Restore(ctx, in.ID, place))
		})
	route(s, op("backups-own-restore-cancel", http.MethodDelete, "/api/v1/backups-own/restore", "Drop a restore that waits for the restart (owner session)", write), owner,
		func(ctx context.Context, _ *none) (*none, error) { return &none{}, ownErr(own.CancelRestore(ctx)) })

	route(s, op("backups-plan-get", http.MethodGet, "/api/v1/backups-plan", "When Popcan is backed up, where to, what is kept and how it is checked", read), anyone,
		func(ctx context.Context, _ *none) (*ownBody[BackupPlan], error) { return answer(own.Plan(ctx)) })
	route(s, op("backups-plan-put", http.MethodPut, "/api/v1/backups-plan", "Change the plan (owner session)", write), owner,
		func(ctx context.Context, in *struct{ Body BackupPlanChange }) (*ownBody[BackupPlan], error) {
			return answer(own.SetPlan(ctx, in.Body))
		})

	route(s, op("backups-places-list", http.MethodGet, "/api/v1/backups-places", "The places backups go to, never with a secret (owner session)", read), owner,
		func(ctx context.Context, _ *none) (*ownBody[BackupPlaces], error) { return answer(own.Places(ctx)) })
	route(s, op("backups-places-look", http.MethodPost, "/api/v1/backups-places-look", "Ask an SFTP server for its host key, to compare it before the place is added, and answer Popcan's own public key (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct {
			Body struct {
				Host string `json:"host" maxLength:"255"`
				Port int    `json:"port,omitempty" minimum:"0" maximum:"65535"`
			}
		},
		) (*ownBody[BackupHost], error) {
			return answer(own.LookPlace(ctx, in.Body.Host, in.Body.Port))
		})
	route(s, op("backups-places-add", http.MethodPost, "/api/v1/backups-places", "Test a place, which takes up to a minute, and add it to the list and the plan when the test passes (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct{ Body BackupPlaceInput }) (*ownBody[BackupPlaceTest], error) {
			return answer(own.SavePlace(ctx, "", in.Body))
		})
	route(s, op("backups-places-change", http.MethodPut, "/api/v1/backups-places/{id}", "Test a changed place and keep the change when the test passes (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body BackupPlaceInput
		},
		) (*ownBody[BackupPlaceTest], error) {
			return answer(own.SavePlace(ctx, in.ID, in.Body))
		})
	route(s, op("backups-places-remove", http.MethodDelete, "/api/v1/backups-places/{id}", "Forget a place and its secrets; the backups there stay (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *placeIn) (*none, error) {
			return &none{}, ownErr(own.RemovePlace(ctx, in.ID))
		})
	route(s, op("backups-places-test", http.MethodPost, "/api/v1/backups-places/{id}/test", "Test a place in the list (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *placeIn) (*ownBody[BackupPlaceTest], error) {
			return answer(own.TestPlace(ctx, in.ID))
		})
	route(s, op("backups-places-accept", http.MethodPost, "/api/v1/backups-places/{id}/accept", "Go on in a suggested place with the backups of the server this one was restored from, which can write there no more. locked: something of another server works there or was cut off there (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *struct {
				Off bool `json:"off,omitempty" doc:"The owner says that whichever server worked there last is off for good, not only the one the backup is of, so what it locked is free"`
			}
		},
		) (*ownBody[BackupPlaceTest], error) {
			off := places.OffLost
			if in.Body != nil && in.Body.Off {
				off = places.OffAll
			}
			return answer(own.AcceptPlace(ctx, in.ID, off))
		})
	route(s, op("backups-places-dismiss", http.MethodDelete, "/api/v1/backups-places-suggested", "Forget the suggested places and their secrets; the backups there stay (owner session)", write), owner,
		func(ctx context.Context, _ *none) (*none, error) { return &none{}, ownErr(own.DismissPlaces(ctx)) })
	registerMove(s, own, recent)
	route(s, op("backups-places-check", http.MethodPost, "/api/v1/backups-places/{id}/check", "Read a part of the backups in a place back, in the background; the result is in backups-places-list (owner session)", write), owner,
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *struct {
				All bool `json:"all,omitempty" doc:"Everything there instead of the next part"`
			}
		},
		) (*none, error) {
			return &none{}, ownErr(own.Check(ctx, in.ID, in.Body != nil && in.Body.All))
		})
	route(s, op("backups-places-try", http.MethodPost, "/api/v1/backups-places/{id}/try", "Restore the newest backup of a place to look at it and drop it again, in the background; the result is in backups-places-list (owner session)", write), owner,
		func(ctx context.Context, in *placeIn) (*none, error) { return &none{}, ownErr(own.Trial(ctx, in.ID)) })

	route(s, op("backups-key-get", http.MethodGet, "/api/v1/backups-key", "How the key of the backups stands, never the key itself (owner session)", read), owner,
		func(ctx context.Context, _ *none) (*ownBody[BackupKeyFacts], error) { return answer(own.Key(ctx)) })
	route(s, op("backups-key-reveal", http.MethodPost, "/api/v1/backups-key/reveal", "Show the key of the backups (owner session signed in recently)", write), recent,
		func(ctx context.Context, _ *none) (*struct {
			CacheControl string `header:"Cache-Control"`
			Body         BackupKeyText
		}, error,
		) {
			k, err := own.ShowKey(ctx)
			if err != nil {
				return nil, ownErr(err)
			}
			return &struct {
				CacheControl string `header:"Cache-Control"`
				Body         BackupKeyText
			}{"no-store", k}, nil
		})
	route(s, op("backups-key-compare", http.MethodPost, "/api/v1/backups-key/compare", "Say whether a saved key is whole and the present one, which then counts as saved (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *keyIn) (*ownBody[BackupKeyAnswer], error) {
			return answer(own.CheckKey(ctx, in.Body.Key))
		})
	route(s, op("backups-key-saved", http.MethodPost, "/api/v1/backups-key/saved", "The owner says that the key with this id is saved (owner session)", write), owner,
		func(ctx context.Context, in *struct {
			Body struct {
				ID string `json:"id" maxLength:"40"`
			}
		},
		) (*none, error) {
			return &none{}, ownErr(own.KeySaved(ctx, in.Body.ID))
		})
	route(s, op("backups-key-put", http.MethodPut, "/api/v1/backups-key", "Put the saved key back when the one on this server is gone or broken (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *keyIn) (*ownBody[BackupKeyFacts], error) {
			return answer(own.PutKey(ctx, in.Body.Key))
		})
	route(s, op("backups-key-change", http.MethodPost, "/api/v1/backups-key/change", "Make a new key and take the old one from every place, in the background; a copy of the backups made before still opens with the old one (owner session signed in recently)", write), recent,
		func(ctx context.Context, _ *none) (*ownBody[BackupKeyFacts], error) {
			return answer(own.ChangeKey(ctx))
		})
	route(s, op("backups-start-over", http.MethodPost, "/api/v1/backups-start-over", "Make a new key and new backups and delete all earlier ones, in the background (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct {
			Body *BackupStartOver
		},
		) (*ownBody[BackupKeyFacts], error) {
			if in.Body == nil {
				in.Body = &BackupStartOver{}
			}
			return answer(own.StartOver(ctx, in.Body.Stolen))
		})
}

func route[I, O any](s *api.Server, o huma.Operation, may func(context.Context) error, h func(context.Context, *I) (*O, error)) {
	api.Register(s, o, func(ctx context.Context, in *I) (*O, error) {
		if err := may(ctx); err != nil {
			return nil, err
		}
		return h(ctx, in)
	})
}
