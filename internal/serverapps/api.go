package serverapps

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

const (
	ScopeRead  = "server.read"
	ScopeDraft = "server.draft"
	ScopeRun   = "server.run"

	EventsPath = "/api/v1/server-jobs/events"
)

// HTTPError is the answer of the API to an error of the service.
func HTTPError(err error) error { return errHTTP(err) }

func errHTTP(err error) error {
	if no, ok := errors.AsType[*SetupError](err); ok {
		if no.Why == WhyFull {
			return api.Coded(http.StatusTooManyRequests, string(no.Why), "too many chats are running")
		}
		return api.Coded(http.StatusConflict, string(no.Why), "no setup can begin now")
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrFilesFull):
		return api.Coded(http.StatusConflict, CodeFilesFull, "these are more or larger files than Popcan keeps for an app; large things go into the app's own folder")
	case errors.Is(err, ErrFileThere):
		return api.Coded(http.StatusConflict, CodeFileThere, "a file of this name is there already")
	case errors.Is(err, ErrRoom):
		return api.Coded(http.StatusConflict, CodeDisk, "the disk of the server has not enough room for this file")
	case errors.Is(err, ErrName):
		return api.Coded(http.StatusUnprocessableEntity, CodeName, "a file cannot have this name")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("this cannot be used")
	case errors.Is(err, ErrValue):
		return api.Coded(http.StatusUnprocessableEntity, "value", "a password the file asks for is missing")
	case errors.Is(err, machines.ErrStore):
		return api.Coded(http.StatusConflict, "store", "no copy of it is known here; accept or add the place of the backups first")
	case errors.Is(err, machines.ErrMainMoves):
		return api.Coded(http.StatusConflict, "main-moves", "Popcan moves to another server now; stop that or wait for its end")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, "busy", "the app is being worked on")
	case errors.Is(err, ErrState):
		return api.Coded(http.StatusConflict, "state", "this is not possible in the state the app is in")
	case errors.Is(err, ErrNoData):
		return api.Coded(http.StatusConflict, CodeNoData, "the data of the app is not on this server; bring it back from a copy first")
	case errors.Is(err, run.ErrAway):
		return api.Coded(http.StatusConflict, CodeDiskAway, "the disk is not connected")
	case errors.Is(err, run.ErrGone):
		return api.Coded(http.StatusConflict, CodeNoData, "the files of the app are not on its disk any more; bring it back from a copy first")
	case errors.Is(err, run.ErrLeft):
		return api.Coded(http.StatusConflict, CodeDiskLeft, "the disk has files of an app of this name already; choose another disk")
	case errors.Is(err, ErrPlaceAway):
		return api.Coded(http.StatusConflict, CodePlaceAway, "no place for the copy can be reached")
	case errors.Is(err, ErrThere):
		return api.Coded(http.StatusConflict, "there", "another app has this name now; put it away or delete it first")
	case errors.Is(err, ErrNoPlace):
		return api.Coded(http.StatusConflict, CodeNoPlace, "no place of the backups takes a copy; without one nothing is put away")
	case errors.Is(err, ErrTaken):
		return api.Coded(http.StatusConflict, "taken", "a removed app of this name still has its data here")
	case errors.Is(err, ErrKnown):
		return api.Coded(http.StatusConflict, "known", "everybody knows this password; change it in the app first")
	case errors.Is(err, ErrChanged):
		return api.Coded(http.StatusConflict, "changed", "the draft changed meanwhile; look at it again")
	case errors.Is(err, ErrYes):
		return api.Coded(http.StatusConflict, "yes", "the owner has to agree to what this plan wants")
	case errors.Is(err, ErrStorage):
		return api.Coded(http.StatusConflict, CodeStorage, "files of the app need a storage; choose one that can take them")
	case errors.Is(err, ErrParts):
		return api.Coded(http.StatusConflict, CodeParts, "a part of the app needs another one that is off; choose first")
	case errors.Is(err, ErrPack):
		return api.Coded(http.StatusConflict, CodePack, "the pack of this app brings more than the app; add the pack")
	case errors.Is(err, ErrFit):
		return api.Coded(http.StatusConflict, "fit", "the app cannot run on that machine")
	case errors.Is(err, ErrLost):
		return api.Coded(http.StatusConflict, "lost", "the machine of the app is gone")
	case errors.Is(err, ErrFull):
		return api.Coded(http.StatusConflict, "full", "too many apps wait to be installed")
	case errors.Is(err, ErrOften):
		return api.Coded(http.StatusTooManyRequests, "often", "too many files were kept or checked in the last hour")
	case errors.Is(err, ErrSecure):
		return api.Coded(http.StatusConflict, CodeSecure, "the app needs a secure address")
	case errors.Is(err, ErrBroken):
		return api.Coded(http.StatusConflict, CodeBroken, "this app does not work at the moment")
	case errors.Is(err, ErrNotice):
		return api.Coded(http.StatusConflict, CodeNotice, "the owner has to read and accept the notice about packs in the panel first")
	case errors.Is(err, run.ErrRegistryLimit):
		return api.Coded(http.StatusServiceUnavailable, CodeRegistryLimit, "the registry gives no more images for a while")
	case errors.Is(err, run.ErrRegistry):
		return api.Coded(http.StatusServiceUnavailable, CodeRegistry, "the registry of an image did not answer as it should")
	case errors.Is(err, ErrUnavailable):
		return api.Coded(http.StatusServiceUnavailable, "away", "the machine of the app does not answer")
	case errors.Is(err, ErrNoPage):
		return api.Coded(http.StatusConflict, "no-page", "the app has no page that answers")
	case errors.Is(err, ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, CodeNotBuilt, "this version of Popcan cannot do this yet")
	case errors.Is(err, ErrTakesNone):
		return api.Coded(http.StatusConflict, "takes-none", "the app has no folder for new files")
	case errors.Is(err, ErrElsewhere):
		return api.Coded(http.StatusConflict, "elsewhere", "files can only be sent to apps on the server Popcan runs on")
	case errors.Is(err, ErrCopy):
		return api.Coded(http.StatusConflict, CodeCopy, "the copy cannot be used")
	}
	return api.Err(err)
}

type body[T any] struct{ Body T }

func answer[T any](v T, err error) (*body[T], error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &body[T]{v}, nil
}

func byOf(ctx context.Context) By {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == "owner" {
		return By{Key: ownersKey, Owner: true}
	}
	return By{Key: p.Kind + ":" + p.TokenID, Label: p.Name}
}

// checked keeps the owner's machines from everybody else.
func checked(ctx context.Context) func(ServerAppCheck, error) (*body[ServerAppCheck], error) {
	return func(c ServerAppCheck, err error) (*body[ServerAppCheck], error) {
		if !byOf(ctx).Owner {
			c.Places, c.Seats, c.Says, c.Storage = []ServerAppPlace{}, nil, "", nil
		}
		return answer(c, err)
	}
}

type AppPath struct {
	App string `path:"app" maxLength:"40"`
}

type jobIn struct {
	ID string `path:"id" maxLength:"40"`
}

type none struct{}

// Register adds the operations whether the part is on or not. While svc is nil it is off.
func Register(s *api.Server, svc Service, on func(context.Context) bool, recent func(context.Context) error) {
	s.PrefixSchemas("github.com/popcan-app/popcan/internal/serverapps/spec", "ServerApp")
	s.PrefixSchemas("github.com/popcan-app/popcan/internal/serverapps/run", "ServerAppLog")
	works := func(ctx context.Context) bool { return svc != nil && on(ctx) }
	op := func(id, method, path, summary, scope string) huma.Operation {
		o := huma.Operation{OperationID: id, Method: method, Path: "/api/v1/server-apps" + path, Summary: summary, Tags: []string{"Server apps"}}
		if scope != "" {
			o = api.Scoped(o, scope)
		}
		return api.Switched(o, works)
	}

	api.Register(s, op("server-apps-list", http.MethodGet, "", "The apps on the server and what each is doing", ScopeRead),
		func(ctx context.Context, _ *none) (*body[[]ServerApp], error) {
			apps, err := svc.List(ctx)
			if !byOf(ctx).Owner {
				for i := range apps {
					apps[i].First = false
				}
			}
			return answer(apps, err)
		})
	api.Register(s, op("server-apps-get", http.MethodGet, "/{app}", "One app with its parts, its file and a plan that waits", ScopeRead),
		func(ctx context.Context, in *AppPath) (*body[ServerAppDetail], error) {
			d, err := svc.Get(ctx, in.App)
			if !byOf(ctx).Owner {
				d.Places, d.Seats, d.Back, d.Card, d.Known, d.First, d.Buckets, d.OneSignIn = []ServerAppPlace{}, nil, nil, nil, nil, false, nil, nil
			}
			return answer(d, err)
		})
	api.Register(s, op("server-apps-logs", http.MethodGet, "/{app}/logs", "The last lines an app wrote, the oldest first. Its passwords are taken out", ScopeRead),
		func(ctx context.Context, in *struct {
			AppPath
			Service string `query:"service" maxLength:"64"`
			Since   int64  `query:"since" minimum:"0" doc:"Unix seconds"`
			Most    int    `query:"most" minimum:"1" maximum:"2000" default:"200"`
		},
		) (*body[ServerAppLog], error) {
			q := ServerAppLogQuery{Service: in.Service, Most: in.Most}
			if in.Since > 0 {
				q.Since = time.Unix(in.Since, 0)
			}
			lines, err := svc.Logs(ctx, in.App, q)
			return answer(ServerAppLog{Lines: lines}, err)
		})
	api.Register(s, op("server-apps-check", http.MethodPost, "/check", "Read a compose file and say what would become of it; nothing is kept", ScopeDraft),
		func(ctx context.Context, in *struct {
			Body struct {
				ServerAppDraft
				App string `json:"app,omitempty" maxLength:"40" doc:"The app it is for; empty takes the name in the file"`
			}
		},
		) (*body[ServerAppCheck], error) {
			return checked(ctx)(svc.Check(ctx, in.Body.App, in.Body.files(), byOf(ctx)))
		})
	api.Register(s, op("server-apps-draft-put", http.MethodPut, "/{app}/draft", "Keep a file for an app, new or not. Nothing that runs changes", ScopeDraft),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppDraft
		},
		) (*body[ServerAppCheck], error) {
			return checked(ctx)(svc.PutDraft(ctx, in.App, in.Body.files(), byOf(ctx)))
		})
	api.Register(s, op("server-apps-draft-refuse", http.MethodDelete, "/{app}/draft", "Refuse the plan that waits and bring back the file of the one that runs (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppDetail], error) {
			return answer(svc.RefuseDraft(ctx, in.App, byOf(ctx)))
		})
	api.Register(s, op("server-apps-apply", http.MethodPost, "/{app}/apply", "Install an app or change it to its newest plan. 409 with the code yes when the owner did not agree to what it wants; a token asks them instead", ScopeRun),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppApply
		},
		) (*body[ServerAppApplied], error) {
			by := byOf(ctx)
			if !by.Owner && (in.Body.Yes || in.Body.Again || in.Body.Machine != "" || in.Body.Seat != "" || len(in.Body.Secrets) > 0 || len(in.Body.Storage) > 0) {
				return nil, api.OwnerOnly(ctx)
			}
			return answer(svc.Apply(ctx, in.App, in.Body, by))
		})
	for _, x := range []struct {
		id, path, summary string
		do                func(ctx context.Context, app string, by By) (ServerJob, error)
	}{
		{"server-apps-start", "/start", "Start an app", func(ctx context.Context, app string, by By) (ServerJob, error) { return svc.Start(ctx, app, by) }},
		{"server-apps-stop", "/stop", "Stop an app until it is started again", func(ctx context.Context, app string, by By) (ServerJob, error) { return svc.Stop(ctx, app, by) }},
		{"server-apps-restart", "/restart", "Stop an app and start it again", func(ctx context.Context, app string, by By) (ServerJob, error) { return svc.Restart(ctx, app, by) }},
	} {
		api.Register(s, op(x.id, http.MethodPost, "/{app}"+x.path, x.summary, ScopeRun),
			func(ctx context.Context, in *AppPath) (*body[ServerJob], error) {
				return answer(x.do(ctx, in.App, byOf(ctx)))
			})
	}
	api.Register(s, op("server-apps-start-empty", http.MethodPost, "/{app}/start-empty", "Start an app whose data is missing without that data. No copy is brought back by itself any more (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerJob], error) {
			return answer(svc.StartEmpty(ctx, in.App, byOf(ctx)))
		})
	api.Register(s, op("server-apps-remove", http.MethodDelete, "/{app}", "Remove an app. Its data and passwords stay unless data is set, which needs a recent sign-in (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Data    bool `query:"data" doc:"Delete its data and passwords too"`
			Buckets bool `query:"buckets" doc:"Delete its files in buckets at a provider too; needs data. Those on a server of the owner go with the data"`
		},
		) (*body[ServerJob], error) {
			if in.Data || in.Buckets {
				if err := recent(ctx); err != nil {
					return nil, err
				}
			}
			if in.Buckets {
				if !in.Data {
					return nil, errHTTP(ErrInvalid)
				}
				return answer(svc.RemoveAll(ctx, in.App, byOf(ctx)))
			}
			return answer(svc.Remove(ctx, in.App, in.Data, byOf(ctx)))
		})
	api.Register(s, op("server-apps-secret-show", http.MethodPost, "/{app}/secrets/{name}/show", "Show a password of an app (owner only, recent sign-in)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Name string `path:"name" maxLength:"128"`
		},
		) (*body[ServerAppShown], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			v, err := svc.ShowSecret(ctx, in.App, in.Name)
			return answer(ServerAppShown{Value: v}, err)
		})

	registerCopies(s, svc, op, recent)
	registerAway(s, svc, op, recent)
	registerFiles(s, svc, op)
	registerShared(s, svc, op, recent)
	registerUpdates(s, svc, op)
	registerMoves(s, svc, op, recent)
	registerShelf(s, svc, op)
	registerSignIn(s, svc, op)
	registerArrange(s, svc, op)
	registerSetup(s, svc, op)

	job := func(id, method, path, summary, scope string) huma.Operation {
		o := op(id, method, path, summary, scope)
		o.Path = "/api/v1/server-jobs" + path
		return o
	}
	api.Register(s, job("server-jobs-get", http.MethodGet, "/{id}", "How far a job of an app is", ScopeRead),
		func(ctx context.Context, in *jobIn) (*body[ServerJob], error) { return answer(svc.Job(ctx, in.ID)) })
	api.Register(s, job("server-jobs-stop", http.MethodPost, "/{id}/stop", "Ask a job to undo what it began (owner only)", ""),
		func(ctx context.Context, in *jobIn) (*body[ServerJob], error) { return answer(svc.StopJob(ctx, in.ID)) })
	s.Mux.Handle("GET "+EventsPath, s.Raw(ScopeRead, func(w http.ResponseWriter, r *http.Request) {
		if !works(r.Context()) {
			http.Error(w, "this part of Popcan is off", http.StatusConflict)
			return
		}
		svc.Events(w, r)
	}))
}

type ServerAppShown struct {
	Value string `json:"value"`
}
