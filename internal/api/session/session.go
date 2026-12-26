package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/textcap"
)

const tag = "Session"

type StateOut struct {
	Body struct {
		HasOwner    bool   `json:"hasOwner"`
		HasPassword bool   `json:"hasPassword"`
		Passkeys    int    `json:"passkeys"`
		SignedIn    bool   `json:"signedIn"`
		Name        string `json:"name,omitempty"`
		// Members says that people the owner invited sign in here too.
		Members bool `json:"members,omitempty"`
		// PasswordAt is when the password was last set, in Unix seconds, for the owner alone; absent when that is not known.
		PasswordAt int64 `json:"passwordAt,omitempty"`
		// Expires is when the panel's own sign-in ends, in Unix seconds; CanExtend says another hour can be had now.
		Expires   int64 `json:"expires,omitempty"`
		CanExtend bool  `json:"canExtend,omitempty"`
	}
}

type cookieOut struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		OK bool `json:"ok"`
	}
}

func signedIn(r api.Request, token string, ttl time.Duration) *cookieOut {
	o := &cookieOut{SetCookie: api.SessionCookieFor(r, token, int(ttl.Seconds()))}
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
	Expires  int64    `json:"expires,omitempty"`
	Revoked  bool     `json:"revoked"`
}

type CreatedTokenOut struct {
	ID      string `json:"id"`
	Token   string `json:"token"`
	Expires int64  `json:"expires,omitempty"`
}

type RecoveryCodesOut struct {
	Left  int      `json:"left"`
	Total int      `json:"total"`
	Codes []string `json:"codes,omitempty"`
}

type ceremonyOut struct {
	Body struct {
		Ceremony string          `json:"ceremony"`
		Options  json.RawMessage `json:"options"`
	}
}

type checkedOut struct {
	Body struct {
		OK     bool        `json:"ok"`
		Server *doctor.Fit `json:"server,omitempty" doc:"What the server has for a phone, only for a setup link that works; ask again to check again"`
	}
}

// Register takes fit to say what the server has for a phone; nil leaves that out. members says whether people the owner invited sign in here.
func Register(s *api.Server, a *auth.Service, at api.SetUpAt, fit func(context.Context) doctor.Fit, members func(context.Context) bool) {
	api.Register(s, api.Public(huma.Operation{OperationID: "session-state", Method: http.MethodGet, Path: "/api/v1/session", Summary: "Sign-in state", Tags: []string{tag}}),
		func(ctx context.Context, _ *struct{}) (*StateOut, error) {
			st, err := a.State(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			o := &StateOut{}
			o.Body.HasOwner, o.Body.HasPassword, o.Body.Passkeys = st.HasOwner, st.HasPassword, st.Passkeys
			o.Body.Members = members != nil && members(ctx)
			if _, ok := api.PrincipalFrom(ctx); ok {
				o.Body.SignedIn = true
				o.Body.Name = st.Name
				if r := api.RequestFrom(ctx); r.Session != "" {
					o.Body.PasswordAt = st.PasswordAt
					if exp, can, err := a.SessionExpiry(ctx, r.Session); err == nil {
						o.Body.Expires, o.Body.CanExtend = exp.Unix(), can
					}
				}
			}
			return o, nil
		})

	api.Register(s, huma.Operation{OperationID: "session-extend", Method: http.MethodPost, Path: "/api/v1/session/extend", Summary: "Give the panel's sign-in another hour in its last minutes", Tags: []string{tag}},
		func(ctx context.Context, _ *struct{}) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" || r.Session == "" {
				return nil, huma.Error403Forbidden("the panel's session only")
			}
			exp, err := a.ExtendSession(ctx, r.Session)
			if err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, r.Session, time.Until(exp)), nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "setup-check", Method: http.MethodPost, Path: "/api/v1/session/setup/check", Summary: "Check a setup or recovery link", Description: "A dead link answers 400 with the code link-used or link-expired, when this server made it, and without a code otherwise. A setup link is used as soon as there is an owner.", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Token   string `json:"token" maxLength:"128"`
				Purpose string `json:"purpose" enum:"setup,recover"`
			}
		},
		) (*checkedOut, error) {
			if err := a.CheckSetupToken(ctx, in.Body.Purpose, in.Body.Token); err != nil {
				return nil, api.Err(err)
			}
			o := &checkedOut{}
			o.Body.OK = true
			if in.Body.Purpose == auth.PurposeSetup && fit != nil {
				f := fit(ctx)
				o.Body.Server = &f
			}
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
			if at != nil {
				r = at(ctx, r)
			}
			return signedIn(r, t, a.SessionTTL(ctx)), nil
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
			return signedIn(r, t, a.SessionTTL(ctx)), nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "sign-in", Method: http.MethodPost, Path: "/api/v1/session/password", Summary: "Sign in with the password", Description: "After too many wrong passwords it answers 429 with the code limited and the seconds to wait in retryAfter.", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Password string `json:"password" maxLength:"1024"`
			}
		},
		) (*cookieOut, error) {
			r := api.RequestFrom(ctx)
			t, err := a.Login(ctx, r.Visitor, in.Body.Password, r.UserAgent)
			if err != nil {
				return nil, api.Err(err)
			}
			if err := a.Replace(ctx, r.Session, t); err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, t, a.SessionTTL(ctx)), nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "passkey-sign-in-begin", Method: http.MethodPost, Path: "/api/v1/session/passkey/begin", Summary: "Start a passkey sign-in", Tags: []string{tag}}),
		func(ctx context.Context, _ *struct{}) (*ceremonyOut, error) {
			r := api.RequestFrom(ctx)
			opts, id, err := a.BeginPasskeyLogin(ctx, r.RP(), r.Visitor)
			if err != nil {
				return nil, api.Err(err)
			}
			o := &ceremonyOut{}
			o.Body.Ceremony, o.Body.Options = id, opts
			return o, nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "passkey-sign-in-finish", Method: http.MethodPost, Path: "/api/v1/session/passkey/finish", Summary: "Finish a passkey sign-in", Description: "A refused passkey answers 401 with the code passkey-refused, one that was asked for too long ago 400 with passkey-expired.", Tags: []string{tag}}),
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
			if err := a.Replace(ctx, r.Session, t); err != nil {
				return nil, api.Err(err)
			}
			return signedIn(r, t, a.SessionTTL(ctx)), nil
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

	api.Register(s, huma.Operation{OperationID: "password-change", Method: http.MethodPut, Path: "/api/v1/session/password", Summary: "Change the password; every other session ends", Tags: []string{tag}},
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
			r := api.RequestFrom(ctx)
			return &struct{}{}, api.Err(a.ChangePassword(ctx, r.Visitor, r.Session, in.Body.Current, in.Body.Next))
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

	api.Register(s, huma.Operation{OperationID: "passkey-add-begin", Method: http.MethodPost, Path: "/api/v1/session/passkeys/begin", Summary: "Start adding a passkey (recent sign-in)", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" maxLength:"80"`
			}
		},
		) (*ceremonyOut, error) {
			if err := recentOwner(ctx, a); err != nil {
				return nil, err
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

	api.Register(s, huma.Operation{OperationID: "passkey-rename", Method: http.MethodPatch, Path: "/api/v1/session/passkeys/{id}", Summary: "Rename a passkey (owner only)", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"1400"`
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"80"`
			}
		},
		) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			err := a.RenamePasskey(ctx, in.ID, in.Body.Name)
			switch {
			case errors.Is(err, auth.ErrNoPasskey):
				return nil, huma.Error404NotFound(err.Error())
			case errors.Is(err, auth.ErrPasskeyName):
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			return &struct{}{}, api.Err(err)
		})

	api.Register(s, huma.Operation{OperationID: "passkey-delete", Method: http.MethodDelete, Path: "/api/v1/session/passkeys/{id}", Summary: "Remove a passkey", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"1400"`
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, api.Err(a.DeletePasskey(ctx, in.ID))
		})

	api.Register(s, huma.Operation{OperationID: "tokens-create", Method: http.MethodPost, Path: "/api/v1/tokens", Summary: "Create an API token (recent sign-in)", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			Body struct {
				Name       string   `json:"name" maxLength:"80"`
				Scopes     []string `json:"scopes" maxItems:"64"`
				Days       int      `json:"days,omitempty" minimum:"0" maximum:"3650" doc:"Lifetime in days; 0 or more than the owner's limit gives the limit"`
				WhileUsed  bool     `json:"whileUsed,omitempty" doc:"The lifetime starts anew with every use; for everyday (lite) tokens with a lifetime only"`
				Autonomous bool     `json:"autonomous,omitempty" doc:"The client runs with nobody watching: it never waits for the owner"`
				Mode       string   `json:"mode,omitempty" enum:"lite,dev" doc:"lite (the default) offers everyday tools and the owner's agent; dev also offers everything that writes code or drives the phone, as far as the scopes go"`
			}
		},
		) (*struct{ Body CreatedTokenOut }, error,
		) {
			if err := recentOwner(ctx, a); err != nil {
				return nil, err
			}
			for _, scope := range in.Body.Scopes {
				if !agentpolicy.Grants(scope) {
					return nil, huma.Error422UnprocessableEntity("there is no right " + textcap.Quote(scope, 80))
				}
			}
			id, tok, exp, err := a.CreateOwnerToken(ctx, in.Body.Name, in.Body.Scopes, time.Duration(in.Body.Days)*24*time.Hour, in.Body.Mode)
			if err != nil {
				return nil, api.Err(err)
			}
			if in.Body.WhileUsed && !exp.IsZero() {
				if err := a.KeepWhileUsed(ctx, id); err != nil {
					return nil, errors.Join(huma.Error422UnprocessableEntity("only an everyday token can last as long as it is used"), a.RevokeAPIToken(ctx, id))
				}
			}
			if in.Body.Autonomous {
				if err := a.MarkAutonomous(ctx, id, true); err != nil {
					return nil, errors.Join(api.Err(err), a.RevokeAPIToken(ctx, id))
				}
			}
			o := &struct{ Body CreatedTokenOut }{Body: CreatedTokenOut{ID: id, Token: tok}}
			if !exp.IsZero() {
				o.Body.Expires = exp.Unix()
			}
			return o, nil
		})

	api.Register(s, huma.Operation{OperationID: "recovery-codes", Method: http.MethodGet, Path: "/api/v1/session/recovery-codes", Summary: "How many recovery codes are left", Tags: []string{tag}},
		func(ctx context.Context, _ *struct{}) (*struct{ Body RecoveryCodesOut }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			n, err := a.RecoveryCodesLeft(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body RecoveryCodesOut }{Body: RecoveryCodesOut{Left: n, Total: auth.RecoveryCodes}}, nil
		})

	api.Register(s, huma.Operation{OperationID: "recovery-codes-new", Method: http.MethodPost, Path: "/api/v1/session/recovery-codes", Summary: "Replace every recovery code with a new set and show it once (signed in recently)", Tags: []string{tag}},
		func(ctx context.Context, _ *struct{}) (*struct{ Body RecoveryCodesOut }, error) {
			if err := recentOwner(ctx, a); err != nil {
				return nil, err
			}
			codes, err := a.NewRecoveryCodes(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body RecoveryCodesOut }{Body: RecoveryCodesOut{Left: len(codes), Total: auth.RecoveryCodes, Codes: codes}}, nil
		})

	api.Register(s, api.Public(huma.Operation{OperationID: "recover-code", Method: http.MethodPost, Path: "/api/v1/session/recover/code", Summary: "Trade a recovery code for a short-lived recovery link", Description: "A code that is mistyped or used answers 401 with the code code-refused.", Tags: []string{tag}}),
		func(ctx context.Context, in *struct {
			Body struct {
				Code string `json:"code" maxLength:"64"`
			}
		},
		) (*struct {
			Body struct {
				Token   string `json:"token"`
				Expires int64  `json:"expires" doc:"Until when recover takes the token, in Unix seconds"`
			}
		}, error,
		) {
			t, err := a.RedeemRecoveryCode(ctx, in.Body.Code)
			if err != nil {
				return nil, api.Err(err)
			}
			o := &struct {
				Body struct {
					Token   string `json:"token"`
					Expires int64  `json:"expires" doc:"Until when recover takes the token, in Unix seconds"`
				}
			}{}
			o.Body.Token, o.Body.Expires = t, a.Now().Add(auth.RecoveryLinkTTL).Unix()
			return o, nil
		})

	api.Register(s, huma.Operation{OperationID: "tokens-autonomous", Method: http.MethodPut, Path: "/api/v1/tokens/{id}/autonomous", Summary: "Say whether the token's client runs with nobody watching", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Autonomous bool `json:"autonomous"`
			}
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			err := a.MarkAutonomous(ctx, in.ID, in.Body.Autonomous)
			if errors.Is(err, auth.ErrBadToken) {
				return nil, huma.Error404NotFound("not found")
			}
			return &struct{}{}, api.Err(err)
		})

	api.Register(s, huma.Operation{OperationID: "tokens-cards", Method: http.MethodPut, Path: "/api/v1/tokens/{id}/cards", Summary: "Say whether the token's client shows cards, so the owner may approve payments and confirmations in it", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Cards bool `json:"cards"`
			}
		},
		) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			err := a.MarkCards(ctx, in.ID, in.Body.Cards)
			if errors.Is(err, auth.ErrBadToken) {
				return nil, huma.Error404NotFound("not found")
			}
			return &struct{}{}, api.Err(err)
		})

	api.Register(s, huma.Operation{OperationID: "tokens-mode", Method: http.MethodPut, Path: "/api/v1/tokens/{id}/mode", Summary: "Pick what a token's client gets: everyday tools or the developer's", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Mode string `json:"mode" enum:"lite,dev"`
			}
		},
		) (*struct{}, error) {
			return &struct{}{}, ownerMark(ctx, func() error { return a.SetMode(ctx, in.ID, in.Body.Mode) })
		})

	api.Register(s, huma.Operation{OperationID: "tokens-chat-rights", Method: http.MethodPut, Path: "/api/v1/tokens/{id}/chat-rights", Summary: "Pick what the agent may do in a lite token's chats: what the token may, or all the agent may", Tags: []string{tag}},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Rights string `json:"rights" enum:"token,agent"`
			}
		},
		) (*struct{}, error) {
			return &struct{}{}, ownerMark(ctx, func() error { return a.SetChatRights(ctx, in.ID, in.Body.Rights) })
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

const recentWindow = 10 * time.Minute

func recentOwner(ctx context.Context, a *auth.Service) error {
	return api.RecentOwner(ctx, a, recentWindow, a.Now())
}

func ownerMark(ctx context.Context, set func() error) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("owner only")
	}
	err := set()
	if errors.Is(err, auth.ErrBadToken) {
		return huma.Error404NotFound("not found")
	}
	return api.Err(err)
}
