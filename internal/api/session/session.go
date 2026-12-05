package session

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

const tag = "Session"

type StateOut struct {
	Body struct {
		HasOwner    bool   `json:"hasOwner"`
		HasPassword bool   `json:"hasPassword"`
		Passkeys    int    `json:"passkeys"`
		SignedIn    bool   `json:"signedIn"`
		Name        string `json:"name,omitempty"`
	}
}

type cookieOut struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		OK bool `json:"ok"`
	}
}

func signedIn(r api.Request, token string) *cookieOut {
	o := &cookieOut{SetCookie: api.SessionCookieFor(r, token, int((30 * 24 * time.Hour).Seconds()))}
	o.Body.OK = true
	return o
}

type PasskeyOut struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed,omitempty"`
}

type TokenOut struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Scopes   []string `json:"scopes"`
	Created  int64    `json:"created"`
	LastUsed int64    `json:"lastUsed,omitempty"`
	Revoked  bool     `json:"revoked"`
}

type ceremonyOut struct {
	Body struct {
		Ceremony string          `json:"ceremony"`
		Options  json.RawMessage `json:"options"`
	}
}

func Register(s *api.Server, a *auth.Service) {
	api.Register(s, api.Public(huma.Operation{OperationID: "session-state", Method: http.MethodGet, Path: "/api/v1/session", Summary: "Sign-in state", Tags: []string{tag}}),
		func(ctx context.Context, _ *struct{}) (*StateOut, error) {
			st, err := a.State(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			o := &StateOut{}
			o.Body.HasOwner, o.Body.HasPassword, o.Body.Passkeys = st.HasOwner, st.HasPassword, st.Passkeys
			if _, ok := api.PrincipalFrom(ctx); ok {
				o.Body.SignedIn = true
				o.Body.Name = st.Name
			}
			return o, nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "setup-check", Method: http.MethodPost, Path: "/api/v1/session/setup/check", Summary: "Check a setup or recovery link", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Token   string `json:"token" maxLength:"128"`
				Purpose string `json:"purpose" enum:"setup,recover"`
			}
		},
		) (*struct {
			Body struct {
				OK bool `json:"ok"`
			}
		}, error,
		) {
			if err := a.CheckSetupToken(ctx, in.Body.Purpose, in.Body.Token); err != nil {
				return nil, api.Err(err)
			}
			o := &struct {
				Body struct {
					OK bool `json:"ok"`
				}
			}{}
			o.Body.OK = true
			return o, nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "setup", Method: http.MethodPost, Path: "/api/v1/session/setup", Summary: "Create the owner from a setup link", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Token    string `json:"token" maxLength:"128"`
				Name     string `json:"name" maxLength:"80"`
				Password string `json:"password" maxLength:"1024"`
			}
		},
		) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			t, err := a.Setup(ctx, in.Body.Token, in.Body.Name, in.Body.Password, r.UserAgent)
			if err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, t), nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "recover", Method: http.MethodPost, Path: "/api/v1/session/recover", Summary: "Set a new password from a recovery link", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Token    string `json:"token" maxLength:"128"`
				Password string `json:"password" maxLength:"1024"`
			}
		},
		) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			t, err := a.Recover(ctx, in.Body.Token, in.Body.Password, r.UserAgent)
			if err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, t), nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "sign-in", Method: http.MethodPost, Path: "/api/v1/session/password", Summary: "Sign in with the password", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Password string `json:"password" maxLength:"1024"`
			}
		},
		) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			t, err := a.Login(ctx, in.Body.Password, r.UserAgent)
			if err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, t), nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "passkey-sign-in-begin", Method: http.MethodPost, Path: "/api/v1/session/passkey/begin", Summary: "Start a passkey sign-in", Tags: []string{tag}}),
		func(ctx context.Context, _ *struct{}) (*ceremonyOut, error) {
			opts, id, err := a.BeginPasskeyLogin(ctx, api.RequestFrom(ctx).RP())
			if err != nil {
				return nil, api.Err(err)
			}
			o := &ceremonyOut{}
			o.Body.Ceremony, o.Body.Options = id, opts
			return o, nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "passkey-sign-in-finish", Method: http.MethodPost, Path: "/api/v1/session/passkey/finish", Summary: "Finish a passkey sign-in", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Ceremony string          `json:"ceremony" maxLength:"128"`
				Response json.RawMessage `json:"response"`
			}
		},
		) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			t, err := a.FinishPasskeyLogin(ctx, r.RP(), in.Body.Ceremony, in.Body.Response, r.UserAgent)
			if err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, t), nil
		})

	api.Register(s, huma.Operation{OperationID: "sign-out", Method: http.MethodDelete, Path: "/api/v1/session", Summary: "Sign out", Tags: []string{tag}},
		func(ctx context.Context, _ *struct{}) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			if r.Session != "" {
				_ = a.Logout(ctx, r.Session)
			}
			o := &cookieOut{SetCookie: api.SessionCookieFor(r, "", -1)}
			o.Body.OK = true
			return o, nil
		})

	api.Register(s, huma.Operation{OperationID: "password-change", Method: http.MethodPut, Path: "/api/v1/session/password", Summary: "Change the password", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			Body struct {
				Current string `json:"current" maxLength:"1024"`
				Next    string `json:"next" maxLength:"1024"`
			}
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, api.Err(a.ChangePassword(ctx, in.Body.Current, in.Body.Next))
		})

	api.Register(s, huma.Operation{OperationID: "passkeys-list", Method: http.MethodGet, Path: "/api/v1/session/passkeys", Summary: "List passkeys", Tags: []string{tag}},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []PasskeyOut }, error) {
			pks, err := a.Passkeys(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			out := make([]PasskeyOut, 0, len(pks))
			for _, p := range pks {
				out = append(out, PasskeyOut{ID: p.ID, Name: p.Name, Created: p.CreatedAt, LastUsed: p.LastUsedAt.Int64})
			}
			return &struct{ Body []PasskeyOut }{Body: out}, nil
		})

	api.Register(s, huma.Operation{OperationID: "passkey-add-begin", Method: http.MethodPost, Path: "/api/v1/session/passkeys/begin", Summary: "Start adding a passkey", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" maxLength:"80"`
			}
		},
		) (*ceremonyOut, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			opts, id, err := a.BeginPasskeyRegistration(ctx, api.RequestFrom(ctx).RP(), in.Body.Name)
			if err != nil {
				return nil, api.Err(err)
			}
			o := &ceremonyOut{}
			o.Body.Ceremony, o.Body.Options = id, opts
			return o, nil
		})

	api.Register(s, huma.Operation{OperationID: "passkey-add-finish", Method: http.MethodPost, Path: "/api/v1/session/passkeys/finish", Summary: "Finish adding a passkey", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			Body struct {
				Ceremony string          `json:"ceremony" maxLength:"128"`
				Response json.RawMessage `json:"response"`
			}
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, api.Err(a.FinishPasskeyRegistration(ctx, api.RequestFrom(ctx).RP(), in.Body.Ceremony, in.Body.Response))
		})

	api.Register(s, huma.Operation{OperationID: "passkey-delete", Method: http.MethodDelete, Path: "/api/v1/session/passkeys/{id}", Summary: "Remove a passkey", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"200"`
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, api.Err(a.DeletePasskey(ctx, in.ID))
		})

	api.Register(s, huma.Operation{OperationID: "tokens-create", Method: http.MethodPost, Path: "/api/v1/tokens", Summary: "Create an API token", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			Body struct {
				Name   string   `json:"name" maxLength:"80"`
				Scopes []string `json:"scopes" maxItems:"64"`
			}
		},
		) (*struct {
			Body struct {
				ID    string `json:"id"`
				Token string `json:"token"`
			}
		}, error,
		) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			id, tok, err := a.CreateAPIToken(ctx, in.Body.Name, in.Body.Scopes)
			if err != nil {
				return nil, api.Err(err)
			}
			o := &struct {
				Body struct {
					ID    string `json:"id"`
					Token string `json:"token"`
				}
			}{}
			o.Body.ID, o.Body.Token = id, tok
			return o, nil
		})

	api.Register(s, huma.Operation{OperationID: "tokens-revoke", Method: http.MethodDelete, Path: "/api/v1/tokens/{id}", Summary: "Revoke an API token", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, api.Err(a.RevokeAPIToken(ctx, in.ID))
		})
}
