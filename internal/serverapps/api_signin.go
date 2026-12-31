package serverapps

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

type SignInEnd string

const (
	SignInDone    SignInEnd = "done"
	SignInRefused SignInEnd = "refused"
	SignInSilent  SignInEnd = "silent"
	// SignInPassword is an app that took the password after the sign-in with Popcan did not work.
	SignInPassword SignInEnd = "password"
)

// ServerAppSignIn is how the owner gets into an app that is opened from the panel.
type ServerAppSignIn struct {
	Known  bool      `json:"known" doc:"Popcan can sign the owner in. false: they do it themselves"`
	Makes  bool      `json:"makes" doc:"The app belongs to whoever signs up first, and Popcan makes the owner's account at the first opening"`
	Takes  bool      `json:"takes" doc:"The owner can give Popcan the login of their own account in the app"`
	Login  string    `json:"login"`
	Secret string    `json:"secret" doc:"The name of the password, for server-apps-secret-show; empty while there is none"`
	Always bool      `json:"always" doc:"The owner is signed in without being asked"`
	Frame  bool      `json:"frame" doc:"The page works inside the panel. false: it opens in a tab of its own"`
	Last   SignInEnd `json:"last" enum:",done,password,refused,silent" doc:"How the last opening from this session of the panel ended: refused is a password the app did not take, silent an app that did not answer, password one that took the password while its sign-in with Popcan did not work. Empty when there was none"`
	At     int64     `json:"at" doc:"When that was, in seconds"`
}

type ServerAppSignInChange struct {
	Always   *bool  `json:"always,omitempty"`
	Login    string `json:"login,omitempty" maxLength:"254" doc:"Goes with password"`
	Password string `json:"password,omitempty" maxLength:"1024" doc:"Kept in the Stash in place of the one Popcan knows. The app is not told"`
}

// SignInService is the part of Service for opening an app signed in.
type SignInService interface {
	// SignIn answers for the session of the panel with this hash.
	SignIn(ctx context.Context, app, session string) (ServerAppSignIn, error)
	ChangeSignIn(ctx context.Context, app, session string, in ServerAppSignInChange) (ServerAppSignIn, error)
}

func registerSignIn(s *api.Server, svc SignInService, op operation) {
	session := func(ctx context.Context) string { return auth.HashToken(api.RequestFrom(ctx).Session) }
	api.Register(s, op("server-apps-signin", http.MethodGet, "/{app}/signin", "How the owner is signed in to an app, and how the last try ended (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppSignIn], error) {
			return answer(svc.SignIn(ctx, in.App, session(ctx)))
		})
	api.Register(s, op("server-apps-signin-put", http.MethodPut, "/{app}/signin", "Say whether the owner is signed in to an app without being asked, or keep another password for it (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppSignInChange
		},
		) (*body[ServerAppSignIn], error) {
			return answer(svc.ChangeSignIn(ctx, in.App, session(ctx), in.Body))
		})
}
