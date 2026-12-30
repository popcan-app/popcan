package vault

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Stash"

func apiErr(err error) error {
	var full *JoinError
	switch {
	case errors.As(err, &full):
		return api.Coded(http.StatusUnprocessableEntity, full.Reason, "the two logins together have more than one login can hold: "+full.Reason)
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid entry")
	case errors.Is(err, ErrOwner):
		return huma.Error403Forbidden("only the owner can set references, change where another entry is used and who reads it, or delete it")
	case errors.Is(err, ErrSlugTaken):
		return api.Coded(http.StatusConflict, "slug-taken", "this slug is taken")
	case errors.Is(err, ErrStale):
		return api.Coded(http.StatusPreconditionFailed, "stale", "the entry was changed in the meantime; get it again and repeat the change")
	case errors.Is(err, ErrDiffers):
		return api.Coded(http.StatusConflict, "differs", "the two hold different passwords, codes or user names; say that this one keeps its own")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many entries")
	case errors.Is(err, ErrUnresolved):
		return huma.Error422UnprocessableEntity("the reference cannot be resolved")
	case errors.Is(err, ErrClosed):
		return huma.Error422UnprocessableEntity("this entry is only for the owner")
	case errors.Is(err, ErrKey):
		return huma.Error500InternalServerError("the stash key is unavailable")
	}
	return api.Err(err)
}

func actorOf(ctx context.Context) StashActor {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == "owner" {
		return StashActor{Kind: byOwner}
	}
	return StashActor{Kind: byClient, Name: p.TokenID}
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

func Register(s *api.Server, svc *Service, signIns api.SignIns, window func(context.Context) time.Duration, now func() time.Time) {
	recent := func(ctx context.Context) error { return api.RecentOwner(ctx, signIns, window(ctx), now()) }
	api.Register(s, op("stash-list", http.MethodGet, "/api/v1/stash", "List Stash entries (never values)", "stash.read"),
		func(ctx context.Context, in *struct {
			Kind   string `query:"kind" enum:"login,key,note,persona,card,"`
			Holds  string `query:"holds" enum:"password,code,passkey," doc:"Only logins that have one"`
			Q      string `query:"q" maxLength:"100" doc:"Part of the name, the login name, the email, a site or an app"`
			App    string `query:"app" maxLength:"255" doc:"Only entries bound to this app target (\"com.pkg\" or \"com.pkg@<user>\")"`
			Cursor string `query:"cursor" maxLength:"512"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body StashListResult }, error) {
			r, err := svc.List(ctx, in.Kind, in.Holds, in.Q, in.App, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashListResult }{Body: r}, nil
		})
	api.Register(s, op("stash-get", http.MethodGet, "/api/v1/stash/{id}", "Get an entry without its value", "stash.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashEntry }, error) {
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			e, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: shown(ctx, e)}, nil
		})
	api.Register(s, op("stash-create", http.MethodPost, "/api/v1/stash", "Create an entry", "stash.write"),
		func(ctx context.Context, in *struct{ Body StashInput }) (*struct{ Body StashEntry }, error) {
			e, err := svc.Create(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: shown(ctx, e)}, nil
		})
	api.Register(s, op("stash-update", http.MethodPut, "/api/v1/stash/{id}", "Change an entry; the value changes only when sent", "stash.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body StashEdit
		},
		) (*struct{ Body StashEntry }, error) {
			change := in.Body.StashInput
			change.Version = in.Body.Version
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			e, err := svc.Update(ctx, in.ID, change, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: shown(ctx, e)}, nil
		})
	api.Register(s, op("stash-delete", http.MethodDelete, "/api/v1/stash/{id}", "Delete an entry; the owner can bring it back for 30 days", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			return &struct{}{}, apiErr(svc.DeleteBy(ctx, in.ID, actorOf(ctx)))
		})
	api.Register(s, op("stash-reveal", http.MethodPost, "/api/v1/stash/{id}/reveal", "Reveal a value (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashSecret }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			v, err := svc.Reveal(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashSecret }{Body: v}, nil
		})
	api.Register(s, op("stash-otp", http.MethodPost, "/api/v1/stash/{id}/otp", "The current one-time code (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashOTP }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			v, err := svc.OTP(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashOTP }{Body: v}, nil
		})
	api.Register(s, op("stash-duplicate", http.MethodPost, "/api/v1/stash/{id}/duplicate", "Copy an entry with its sealed values (owner session only)", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashEntry }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			e, err := svc.Duplicate(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: e}, nil
		})
	api.Register(s, op("stash-slots", http.MethodGet, "/api/v1/stash-slots", "List the slots skills declared and what fills them (never values)", "stash.read"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Slots []StashSlot `json:"slots"`
			}
		}, error,
		) {
			list, err := svc.Slots(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			out := &struct {
				Body struct {
					Slots []StashSlot `json:"slots"`
				}
			}{}
			out.Body.Slots = list
			return out, nil
		})
	api.Register(s, op("stash-slot-link", http.MethodPut, "/api/v1/stash-slots/{key}", "Fill a slot with a saved entry or empty it (owner session only)", "stash.write"),
		func(ctx context.Context, in *struct {
			Key  string `path:"key" maxLength:"64"`
			Body struct {
				Profile int    `json:"profile,omitempty" minimum:"0" maximum:"999"`
				Entry   string `json:"entry" maxLength:"40" doc:"The id of the entry; empty empties the slot and leaves the entry in Stash"`
			}
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, apiErr(svc.LinkSlot(ctx, in.Key, in.Body.Profile, in.Body.Entry))
		})
	registerTidy(s, svc)
	registerEarlier(s, svc, recent)
	api.Register(s, op("stash-clear", http.MethodDelete, "/api/v1/stash", "Delete every entry for good, also what was recently deleted; what Popcan keeps for itself stays (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Deleted int `json:"deleted"`
			}
		}, error,
		) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			n, err := svc.Clear(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			out := &struct {
				Body struct {
					Deleted int `json:"deleted"`
				}
			}{}
			out.Body.Deleted = n
			return out, nil
		})
	api.Register(s, op("stash-export", http.MethodPost, "/api/v1/stash/export", "All logins with their passwords as CSV; passkeys cannot leave (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body StashExport }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			x, err := svc.Export(ctx, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashExport }{Body: x}, nil
		})
	importOp := op("stash-import", http.MethodPost, "/api/v1/stash/import", "Import logins from a CSV export (owner session only)", "stash.write")
	importOp.MaxBodyBytes = 3 << 20
	api.Register(s, importOp,
		func(ctx context.Context, in *struct {
			Body struct {
				CSV string `json:"csv" maxLength:"1048576"`
			}
		},
		) (*struct{ Body StashImportResult }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			r, err := svc.Import(ctx, []byte(in.Body.CSV), actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashImportResult }{Body: r}, nil
		})
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("owner only")
	}
	return nil
}

// shown leaves out what a token has no right to list elsewhere: the owner's services and aliases.
func shown(ctx context.Context, e StashEntry) StashEntry {
	if ownerOnly(ctx) != nil {
		e.Services, e.Alias = []StashService{}, nil
	}
	return e
}

type entryOut struct{ Body StashEntry }

func answer(e StashEntry, err error) (*entryOut, error) {
	if err != nil {
		return nil, apiErr(err)
	}
	return &entryOut{Body: e}, nil
}

func registerTidy(s *api.Server, svc *Service) {
	type deletedOut struct {
		Body struct {
			Items []StashDeleted `json:"items"`
		}
	}
	api.Register(s, op("stash-deleted", http.MethodGet, "/api/v1/stash-deleted", "List recently deleted entries, kept for 30 days (owner session only)", "stash.read"),
		func(ctx context.Context, _ *struct{}) (*deletedOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Deleted(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			out := &deletedOut{}
			out.Body.Items = l
			return out, nil
		})
	api.Register(s, op("stash-restore", http.MethodPost, "/api/v1/stash-deleted/{id}/restore", "Bring a deleted entry back (owner session only)", "stash.write"),
		func(ctx context.Context, in *idIn) (*entryOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return answer(svc.Restore(ctx, in.ID, actorOf(ctx)))
		})
	api.Register(s, op("stash-purge", http.MethodDelete, "/api/v1/stash-deleted/{id}", "Delete a deleted entry for good (owner session only)", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Purge(ctx, in.ID))
		})
	api.Register(s, op("stash-passkey-remove", http.MethodDelete, "/api/v1/stash/{id}/passkeys/{passkey}", "Take a passkey off a login; it can be brought back for 30 days (owner session only)", "stash.write"),
		func(ctx context.Context, in *struct {
			ID      string `path:"id" maxLength:"40"`
			Passkey string `path:"passkey" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.RemovePasskey(ctx, in.ID, in.Passkey, actorOf(ctx)))
		})
	type alikeOut struct {
		Body struct {
			Pairs []StashAlike `json:"pairs"`
		}
	}
	api.Register(s, op("stash-alike", http.MethodGet, "/api/v1/stash-alike", "List logins that look like duplicates (owner session only)", "stash.read"),
		func(ctx context.Context, _ *struct{}) (*alikeOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Alike(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			out := &alikeOut{}
			out.Body.Pairs = l
			return out, nil
		})
	api.Register(s, op("stash-apart", http.MethodPost, "/api/v1/stash-alike/apart", "Say that two logins are not one account (owner session only)", "stash.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				A string `json:"a" maxLength:"40"`
				B string `json:"b" maxLength:"40"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Apart(ctx, in.Body.A, in.Body.B))
		})
	api.Register(s, op("stash-join", http.MethodPost, "/api/v1/stash/{id}/join", "Join another login into this one (owner session only)", "stash.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				From string `json:"from" maxLength:"40"`
				Name string `json:"name,omitempty" maxLength:"200" doc:"What the joined login is called; its own name when left out"`
				Keep bool   `json:"keep,omitempty" doc:"This login keeps its own password, code and user name where the two differ; without it such a join is refused with 409"`
			}
		},
		) (*entryOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return answer(svc.Join(ctx, in.ID, in.Body.From, in.Body.Keep, in.Body.Name, actorOf(ctx)))
		})
	api.Register(s, op("stash-take-out", http.MethodPost, "/api/v1/stash/{id}/take-out", "Take a joined login out again, with what it brought (owner session only)", "stash.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Part string `json:"part" maxLength:"40"`
			}
		},
		) (*entryOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return answer(svc.TakeOut(ctx, in.ID, in.Body.Part, actorOf(ctx)))
		})
}

type earlierIn struct {
	ID      string `path:"id" maxLength:"40"`
	Earlier string `path:"earlier" maxLength:"40"`
}

func registerEarlier(s *api.Server, svc *Service, recent func(context.Context) error) {
	type earlierOut struct {
		Body struct {
			Items []StashEarlier `json:"items"`
		}
	}
	allowed := func(ctx context.Context, id string) error {
		if err := recent(ctx); err != nil {
			return err
		}
		if err := svc.Listed(ctx, id); err != nil {
			return apiErr(err)
		}
		return nil
	}
	api.Register(s, op("stash-earlier", http.MethodGet, "/api/v1/stash/{id}/earlier", "List the earlier values of an entry, never the values themselves (owner session only)", "stash.read"),
		func(ctx context.Context, in *idIn) (*earlierOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.Listed(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			l, err := svc.Earlier(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			out := &earlierOut{}
			out.Body.Items = l
			return out, nil
		})
	api.Register(s, op("stash-earlier-reveal", http.MethodPost, "/api/v1/stash/{id}/earlier/{earlier}/reveal", "Reveal an earlier value (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *earlierIn) (*struct{ Body StashSecret }, error) {
			if err := allowed(ctx, in.ID); err != nil {
				return nil, err
			}
			v, err := svc.RevealEarlier(ctx, in.ID, in.Earlier, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashSecret }{Body: v}, nil
		})
	api.Register(s, op("stash-earlier-restore", http.MethodPost, "/api/v1/stash/{id}/earlier/{earlier}/restore", "Bring an earlier value back; the one it replaces is kept (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *earlierIn) (*entryOut, error) {
			if err := allowed(ctx, in.ID); err != nil {
				return nil, err
			}
			return answer(svc.BringBack(ctx, in.ID, in.Earlier, actorOf(ctx)))
		})
	api.Register(s, op("stash-earlier-forget", http.MethodDelete, "/api/v1/stash/{id}/earlier/{earlier}", "Delete an earlier value for good (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *earlierIn) (*struct{}, error) {
			if err := allowed(ctx, in.ID); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.ForgetEarlier(ctx, in.ID, in.Earlier, actorOf(ctx)))
		})
}
