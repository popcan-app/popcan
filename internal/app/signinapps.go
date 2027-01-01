package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/oidc"
)

const ownersName = "Owner"

// appSignIn tells the sign-in of server apps who somebody is and where an app opens.
type appSignIn struct{ a *App }

var (
	_ oidc.People = appSignIn{}
	_ oidc.Apps   = appSignIn{}
)

func (a *App) newOneSignIn() *oidc.Provider {
	return oidc.New(oidc.Options{Q: a.Store.Q, People: appSignIn{a}, Apps: appSignIn{a}, Now: time.Now, Log: a.Log})
}

func (s appSignIn) SignInOf(ctx context.Context, app string) (oidc.Place, error) {
	if !s.a.serverAppsOn(ctx) || s.a.serverSide.manager == nil {
		return oidc.Place{}, oidc.ErrOff
	}
	return s.a.serverSide.manager.SignInOf(ctx, app)
}

// May knows somebody without a session from the arrangement of an app and from Popcan's own look at it. oidc answers no browser
// without one.
func (s appSignIn) May(ctx context.Context, app string, w oidc.Who) error {
	if w.Session == "" {
		if w.Person == "" {
			return nil
		}
		_, err := s.a.Store.Q.PersonGet(ctx, w.Person)
		if errors.Is(err, sql.ErrNoRows) {
			return oidc.ErrClosed
		}
		return err
	}
	err := s.a.serverSide.names.May(ctx, appdoor.Visitor{Session: w.Session, Person: w.Person}, app)
	if errors.Is(err, appdoor.ErrClosed) || errors.Is(err, appdoor.ErrSignedOut) || errors.Is(err, appdoor.ErrNoApp) {
		return oidc.ErrClosed
	}
	return err
}

// lastingLogin is empty while nobody gives any.
func (a *App) lastingLogin(ctx context.Context, person string) (string, error) {
	by, ok := a.serverSide.people.(interface {
		LoginOf(ctx context.Context, id string) (string, error)
	})
	if !ok {
		return "", nil
	}
	return by.LoginOf(ctx, person)
}

func (s appSignIn) Claims(ctx context.Context, app string, w oidc.Who, joining bool) (oidc.Claims, error) {
	out, lasting := oidc.Claims{Name: cmp.Or(strings.TrimSpace(s.a.Settings.Get(ctx, "server.ownerName")), ownersName)}, ""
	if w.Person != "" {
		p, err := s.a.Store.Q.PersonGet(ctx, w.Person)
		if errors.Is(err, sql.ErrNoRows) {
			return oidc.Claims{}, oidc.ErrClosed
		}
		if err != nil {
			return oidc.Claims{}, err
		}
		out.Name, lasting = p.Name, p.Login
		if lasting == "" {
			if lasting, err = s.a.lastingLogin(ctx, w.Person); err != nil {
				return oidc.Claims{}, err
			}
		}
	}
	login, joined, err := s.a.serverSide.manager.LoginAt(ctx, app, w.Person, lasting, joining)
	if err != nil {
		return oidc.Claims{}, err
	}
	out.Login = login
	out.Sub, out.UID, out.Mail = s.a.serverSide.oneSignIn.Derived(app, w)
	if joined {
		out.UID = login
		if strings.Contains(login, "@") {
			out.Mail = login
		}
	}
	return out, nil
}
