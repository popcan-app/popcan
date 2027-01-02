package appposts

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

// CodeNotBuilt is what a part answers that is not there yet.
const CodeNotBuilt = "not-built"

func errHTTP(err error) error {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoApp):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("this cannot be used")
	case errors.Is(err, ErrNothing):
		return api.Coded(http.StatusConflict, "nothing", "the app sends nothing that Popcan can set up or try")
	case errors.Is(err, ErrElsewhere):
		return api.Coded(http.StatusConflict, "elsewhere", "only apps on the server Popcan runs on can write to it")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, "busy", "the app is being worked on")
	case errors.Is(err, ErrDiskAway):
		return api.Coded(http.StatusConflict, "disk-away", "the disk is not connected")
	case errors.Is(err, ErrNoData):
		return api.Coded(http.StatusConflict, "no-data", "the data of the app is not on this server; bring it back from a copy first")
	case errors.Is(err, ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, CodeNotBuilt, "this version of Popcan cannot do this yet")
	}
	return api.Err(err)
}

type (
	none         struct{}
	reply[T any] struct{ Body T }
)

// What is embedded in an input has to be exported, or its fields are lost.

type AppPostApp struct {
	App string `path:"app" maxLength:"40"`
}

type AppPostPath struct {
	ID string `path:"id" maxLength:"40"`
}

type AppPostPage struct {
	Cursor string `query:"cursor" maxLength:"128"`
	Limit  int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

func owners[I, O any](s *api.Server, o huma.Operation, do func(context.Context, *I) (O, error)) {
	api.Register(s, o, func(ctx context.Context, in *I) (*reply[O], error) {
		if err := api.OwnerOnly(ctx); err != nil {
			return nil, err
		}
		v, err := do(ctx, in)
		if err != nil {
			return nil, errHTTP(err)
		}
		return &reply[O]{v}, nil
	})
}

func ownersDo[I any](s *api.Server, o huma.Operation, do func(context.Context, *I) error) {
	api.Register(s, o, func(ctx context.Context, in *I) (*none, error) {
		if err := api.OwnerOnly(ctx); err != nil {
			return nil, err
		}
		if err := do(ctx, in); err != nil {
			return nil, errHTTP(err)
		}
		return &none{}, nil
	})
}

// Register adds the operations whether the part is on or not.
func Register(s *api.Server, svc Service, on func(context.Context) bool) {
	op := func(id, method, path, summary string) huma.Operation {
		return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1" + path, Summary: summary, Tags: []string{"Messages of apps"}}, on)
	}
	const page, post = "/server-apps/{app}/messages", "/app-posts/{id}"

	owners(s, op("server-apps-messages", http.MethodGet, page, "Whether the messages and the mail of an app reach Popcan, where they go and who gets them (owner only)"),
		func(ctx context.Context, in *AppPostApp) (ServerAppMessages, error) { return svc.Page(ctx, in.App) })
	owners(s, op("server-apps-messages-set", http.MethodPatch, page, "Say where the messages of an app go and who gets them; what is left out stays (owner only)"),
		func(ctx context.Context, in *struct {
			AppPostApp
			Body ServerAppMessagesChange
		},
		) (ServerAppMessages, error) {
			return svc.Change(ctx, in.App, in.Body)
		})
	owners(s, op("server-apps-messages-setup", http.MethodPost, page+"/setup", "Let an app write to Popcan and set it up as its pack says, once more after it failed; restarts the app. Without a pack the owner enters the rest in the app (owner only)"),
		func(ctx context.Context, in *AppPostApp) (AppPostJob, error) { return svc.Setup(ctx, in.App) })
	owners(s, op("server-apps-messages-try", http.MethodPost, page+"/try", "Have an app send a test of each kind it can (owner only)"),
		func(ctx context.Context, in *AppPostApp) (AppPostJob, error) { return svc.Try(ctx, in.App) })

	owners(s, op("app-posts-list", http.MethodGet, "/app-posts", "Messages and mail of apps, the newest first. Of mail for somebody else only the app, the person and the time (owner only)"),
		func(ctx context.Context, in *struct {
			AppPostPage
			App  string `query:"app" maxLength:"40"`
			Day  string `query:"day" format:"date" doc:"A day in the owner's time zone"`
			Kind string `query:"kind" enum:"message,mail"`
		},
		) (AppPostList, error) {
			return svc.List(ctx, Query{App: in.App, Kind: Kind(in.Kind), Day: in.Day, Cursor: in.Cursor, Limit: in.Limit})
		})
	owners(s, op("app-posts-get", http.MethodGet, post, "One message or mail (owner only)"),
		func(ctx context.Context, in *AppPostPath) (AppPost, error) { return svc.Get(ctx, in.ID) })
	ownersDo(s, op("app-posts-read", http.MethodPost, post+"/read", "Mark one of the owner's as read (owner only)"),
		func(ctx context.Context, in *AppPostPath) error { return svc.Read(ctx, in.ID) })
	ownersDo(s, op("app-posts-delete", http.MethodDelete, post, "Delete one (owner only)"),
		func(ctx context.Context, in *AppPostPath) error { return svc.Delete(ctx, in.ID) })
	owners(s, op("app-posts-show", http.MethodPost, post+"/show", "Show a mail that is for somebody else. It is written into the history, and the person sees it (owner only)"),
		func(ctx context.Context, in *AppPostPath) (AppPost, error) { return svc.Show(ctx, in.ID) })
	owners(s, op("app-posts-whose", http.MethodPost, post+"/whose", "Say whose an unknown address is, for this mail and every later one of the app (owner only)"),
		func(ctx context.Context, in *struct {
			AppPostPath
			Body struct {
				Person string `json:"person" maxLength:"40" doc:"Empty is the owner"`
			}
		},
		) (AppPost, error) {
			return svc.Whose(ctx, in.ID, in.Body.Person)
		})

	mine := func(id, method, path, summary string) huma.Operation {
		return api.Members(op(id, method, "/me/messages"+path, summary))
	}
	api.Register(s, mine("me-messages-list", http.MethodGet, "", "Messages and mail of apps for this person, the newest first (members only)"),
		func(ctx context.Context, in *AppPostPage) (*reply[AppPostList], error) {
			return members(ctx, func(who string) (AppPostList, error) { return svc.Mine(ctx, who, in.Cursor, in.Limit) })
		})
	api.Register(s, mine("me-messages-get", http.MethodGet, "/{id}", "One message or mail for this person (members only)"),
		func(ctx context.Context, in *AppPostPath) (*reply[AppPost], error) {
			return members(ctx, func(who string) (AppPost, error) { return svc.GetMine(ctx, who, in.ID) })
		})
	api.Register(s, mine("me-messages-read", http.MethodPost, "/{id}/read", "Mark one as read (members only)"),
		func(ctx context.Context, in *AppPostPath) (*none, error) {
			_, err := members(ctx, func(who string) (none, error) { return none{}, svc.ReadMine(ctx, who, in.ID) })
			return &none{}, err
		})
	api.Register(s, mine("me-messages-delete", http.MethodDelete, "/{id}", "Delete one for this person (members only)"),
		func(ctx context.Context, in *AppPostPath) (*none, error) {
			_, err := members(ctx, func(who string) (none, error) { return none{}, svc.DeleteMine(ctx, who, in.ID) })
			return &none{}, err
		})
}

// members refuses the owner, who has their own list.
func members[O any](ctx context.Context, do func(person string) (O, error)) (*reply[O], error) {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind != auth.KindMember || p.Person == "" {
		return nil, api.Coded(http.StatusForbidden, "owner", "this is for the people the owner invited")
	}
	v, err := do(p.Person)
	if err != nil {
		return nil, errHTTP(err)
	}
	return &reply[O]{v}, nil
}
