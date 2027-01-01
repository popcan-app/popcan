package people

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/secrets"
)

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid), errors.Is(err, secrets.ErrInvalid):
		return huma.Error422UnprocessableEntity("this cannot be used")
	case errors.Is(err, ErrLimit):
		return api.Coded(http.StatusConflict, "limit", "there are too many")
	case errors.Is(err, ErrLast):
		return api.Coded(http.StatusConflict, "last", "this is the only passkey; without it there is no way back in")
	case errors.Is(err, ErrMade):
		return api.Coded(http.StatusConflict, "made", "Popcan made this account, and nobody else knows its password")
	case errors.Is(err, ErrOld):
		return huma.NewError(http.StatusPreconditionRequired, "sign in again to continue")
	}
	if errors.Is(err, secrets.ErrUnavailable) {
		return huma.Error503ServiceUnavailable("Stash does not answer")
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

type none struct{}

func done(err error) (*none, error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &none{}, nil
}

type PersonPath struct {
	ID string `path:"id" maxLength:"40"`
}

type LoginPath struct {
	PersonPath
	App string `path:"app" maxLength:"40"`
}

type PasskeyPath struct {
	ID string `path:"id" maxLength:"1400"`
}

type PersonInviteToken struct {
	Token string `json:"token" maxLength:"128"`
}

type tokenIn struct{ Body PersonInviteToken }

type PersonCeremonyEnd struct {
	Ceremony string          `json:"ceremony" maxLength:"128"`
	Response json.RawMessage `json:"response"`
}

type finishIn struct{ Body PersonCeremonyEnd }

type signedOut struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		OK bool `json:"ok"`
	}
}

func visitorOf(ctx context.Context) Visitor {
	r := api.RequestFrom(ctx)
	v := Visitor{RP: r.RP(), Name: r.Visitor, UserAgent: r.UserAgent}
	if p, _ := api.PrincipalFrom(ctx); p.Kind == auth.KindMember {
		v.Session = r.Session
	}
	return v
}

func signed(ctx context.Context, s Signed, err error) (*signedOut, error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	out := &signedOut{SetCookie: api.CookieFor(api.RequestFrom(ctx), api.MemberCookie, s.Token, int(time.Until(s.Expires)/time.Second))}
	out.Body.OK = true
	return out, nil
}

// memberOf refuses the owner, who has nothing of a member's.
func memberOf(ctx context.Context) (person, token string, err error) {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind != auth.KindMember || p.Person == "" {
		return "", "", api.Coded(http.StatusForbidden, "owner", "this is for the people the owner invited")
	}
	return p.Person, api.RequestFrom(ctx).Session, nil
}

// Register adds the operations whether the part is on or not. While svc is nil it is off.
func Register(s *api.Server, svc Service, on func(context.Context) bool, recent func(context.Context) error) {
	works := func(ctx context.Context) bool { return svc != nil && on(ctx) }
	op := func(id, method, path, summary string) huma.Operation {
		return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1" + path, Summary: summary, Tags: []string{"People"}}, works)
	}
	owners(s, svc, op, recent)
	visitors(s, svc, op)
	members(s, svc, op)
}

type maker = func(id, method, path, summary string) huma.Operation

func owners(s *api.Server, svc Service, op maker, recent func(context.Context) error) {
	api.Register(s, op("people-list", http.MethodGet, "/people", "The people the owner lets into apps (owner only)"),
		func(ctx context.Context, _ *none) (*body[[]Person], error) { return answer(svc.List(ctx)) })
	api.Register(s, op("people-invite", http.MethodPost, "/people", "Add a person and make their invitation (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				PersonInput
				Apps []string `json:"apps" maxItems:"200"`
			}
		},
		) (*body[PersonInvitation], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.Invite(ctx, in.Body.PersonInput, in.Body.Apps))
		})
	api.Register(s, op("people-invite-again", http.MethodPost, "/people/{id}/invitation", "Make a new invitation for a lost link or passkey; the link before it, every passkey and every sign-in of the person end (owner only, recent sign-in)"),
		func(ctx context.Context, in *PersonPath) (*body[PersonInvitation], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.InviteAgain(ctx, in.ID))
		})
	api.Register(s, op("people-update", http.MethodPatch, "/people/{id}", "Change a person's name and address (owner only)"),
		func(ctx context.Context, in *struct {
			PersonPath
			Body PersonInput
		},
		) (*body[Person], error) {
			return answer(svc.Update(ctx, in.ID, in.Body))
		})
	api.Register(s, op("people-apps-put", http.MethodPut, "/people/{id}/apps", "Say which apps a person may open; what is not listed closes at once (owner only)"),
		func(ctx context.Context, in *struct {
			PersonPath
			Body struct {
				Apps []string `json:"apps" maxItems:"200"`
			}
		},
		) (*body[Person], error) {
			return answer(svc.SetApps(ctx, in.ID, in.Body.Apps))
		})
	api.Register(s, op("people-login-put", http.MethodPut, "/people/{id}/logins/{app}", "Keep the sign-in a person has in an app, for them to see (owner only)"),
		func(ctx context.Context, in *struct {
			LoginPath
			Body PersonLogin
		},
		) (*none, error) {
			return done(svc.SetLogin(ctx, in.ID, in.App, in.Body))
		})
	api.Register(s, op("people-login-delete", http.MethodDelete, "/people/{id}/logins/{app}", "Forget the sign-in a person has in an app (owner only)"),
		func(ctx context.Context, in *LoginPath) (*none, error) {
			return done(svc.DeleteLogin(ctx, in.ID, in.App))
		})
	api.Register(s, op("people-sign-out", http.MethodPost, "/people/{id}/sign-out", "Sign a person out everywhere (owner only)"),
		func(ctx context.Context, in *PersonPath) (*none, error) { return done(svc.SignOut(ctx, in.ID)) })
	api.Register(s, op("people-remove", http.MethodDelete, "/people/{id}", "Remove a person with their passkeys and sign-ins (owner only, recent sign-in)"),
		func(ctx context.Context, in *PersonPath) (*none, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return done(svc.Remove(ctx, in.ID))
		})
}

func visitors(s *api.Server, svc Service, op maker) {
	open := func(id, path, summary string) huma.Operation {
		return api.Public(op(id, http.MethodPost, path, summary))
	}
	back := func(o huma.Operation) huma.Operation {
		security := o.Security
		o = api.Members(o)
		o.Security = security
		return o
	}
	api.Register(s, open("me-invite-check", "/me/invitation/check", "Whether an invitation works, for whom and for which apps"),
		func(ctx context.Context, in *tokenIn) (*body[Invited], error) {
			return answer(svc.CheckInvite(ctx, visitorOf(ctx), in.Body.Token))
		})
	api.Register(s, open("me-invite-begin", "/me/invitation/begin", "Start making the first passkey of an invited person"),
		func(ctx context.Context, in *tokenIn) (*body[PersonCeremony], error) {
			return answer(svc.BeginInvite(ctx, visitorOf(ctx), in.Body.Token))
		})
	api.Register(s, back(open("me-invite-finish", "/me/invitation/finish", "Keep the passkey, use the invitation up and sign in")),
		func(ctx context.Context, in *finishIn) (*signedOut, error) {
			got, err := svc.FinishInvite(ctx, visitorOf(ctx), in.Body.Ceremony, in.Body.Response)
			return signed(ctx, got, err)
		})
	api.Register(s, open("me-sign-in-begin", "/me/sign-in/begin", "Start the sign-in of an invited person"),
		func(ctx context.Context, _ *none) (*body[PersonCeremony], error) {
			return answer(svc.BeginSignIn(ctx, visitorOf(ctx)))
		})
	api.Register(s, back(open("me-sign-in-finish", "/me/sign-in/finish", "Finish the sign-in of an invited person")),
		func(ctx context.Context, in *finishIn) (*signedOut, error) {
			got, err := svc.FinishSignIn(ctx, visitorOf(ctx), in.Body.Ceremony, in.Body.Response)
			return signed(ctx, got, err)
		})
}

func members(s *api.Server, svc Service, op maker) {
	mine := func(id, method, path, summary string) huma.Operation {
		return api.Members(op(id, method, "/me"+path, summary))
	}
	api.Register(s, mine("me-get", http.MethodGet, "", "Who is signed in (members only)"),
		func(ctx context.Context, _ *none) (*body[Me], error) {
			who, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return answer(svc.Me(ctx, who, token))
		})
	api.Register(s, mine("me-apps", http.MethodGet, "/apps", "The apps this person may open (members only)"),
		func(ctx context.Context, _ *none) (*body[[]MyApp], error) {
			who, _, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return answer(svc.Apps(ctx, who))
		})
	api.Register(s, mine("me-login-show", http.MethodPost, "/apps/{app}/login", "Show this person's own sign-in in an app (members only)"),
		func(ctx context.Context, in *struct {
			App string `path:"app" maxLength:"40"`
		},
		) (*body[PersonLogin], error) {
			who, _, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return answer(svc.Login(ctx, who, in.App))
		})
	api.Register(s, mine("me-passkeys-list", http.MethodGet, "/passkeys", "This person's passkeys (members only)"),
		func(ctx context.Context, _ *none) (*body[[]MyPasskey], error) {
			who, _, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return answer(svc.Passkeys(ctx, who))
		})
	api.Register(s, mine("me-passkeys-begin", http.MethodPost, "/passkeys/begin", "Start adding a passkey (members only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" maxLength:"80"`
			}
		},
		) (*body[PersonCeremony], error) {
			who, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			if err := svc.Recent(ctx, who, token); err != nil {
				return nil, errHTTP(err)
			}
			return answer(svc.BeginPasskey(ctx, who, visitorOf(ctx), in.Body.Name))
		})
	api.Register(s, mine("me-passkeys-finish", http.MethodPost, "/passkeys/finish", "Keep the new passkey (members only)"),
		func(ctx context.Context, in *finishIn) (*none, error) {
			who, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return done(svc.FinishPasskey(ctx, who, token, visitorOf(ctx), in.Body.Ceremony, in.Body.Response))
		})
	api.Register(s, mine("me-passkeys-rename", http.MethodPatch, "/passkeys/{id}", "Rename a passkey (members only)"),
		func(ctx context.Context, in *struct {
			PasskeyPath
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"80"`
			}
		},
		) (*none, error) {
			who, _, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return done(svc.RenamePasskey(ctx, who, in.ID, in.Body.Name))
		})
	api.Register(s, mine("me-passkeys-delete", http.MethodDelete, "/passkeys/{id}", "Remove a passkey, never the last one, and sign out every other browser (members only)"),
		func(ctx context.Context, in *PasskeyPath) (*none, error) {
			who, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return done(svc.DeletePasskey(ctx, who, token, in.ID))
		})
	api.Register(s, mine("me-sessions-list", http.MethodGet, "/sessions", "The browsers this person is signed in with (members only)"),
		func(ctx context.Context, _ *none) (*body[[]MySession], error) {
			who, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return answer(svc.Sessions(ctx, who, token))
		})
	api.Register(s, mine("me-sessions-end", http.MethodDelete, "/sessions", "Sign this person out everywhere but here (members only)"),
		func(ctx context.Context, _ *none) (*none, error) {
			who, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			return done(svc.SignOutOthers(ctx, who, token))
		})
	api.Register(s, mine("me-sign-out", http.MethodDelete, "", "Sign this person out here (members only)"),
		func(ctx context.Context, _ *none) (*signedOut, error) {
			_, token, err := memberOf(ctx)
			if err != nil {
				return nil, err
			}
			if err := svc.SignOutMe(ctx, token); err != nil {
				return nil, errHTTP(err)
			}
			out := &signedOut{SetCookie: api.CookieFor(api.RequestFrom(ctx), api.MemberCookie, "", -1)}
			out.Body.OK = true
			return out, nil
		})
}
