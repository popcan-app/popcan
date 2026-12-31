package serverapps

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// ownersLogin is the name the owner's account has in an app that belongs to whoever signs up first, and ownersSecret what
	// the password of the owner is kept as that no file names.
	ownersLogin  = "owner"
	ownersSecret = "popcan.owner"
	// maxOpenings is how many last openings are remembered. The oldest goes.
	maxOpenings = 200
)

// opening is an app as one session of the panel opens it.
type opening struct{ app, session string }

type openingEnd struct {
	how SignInEnd
	at  int64
}

func (m *Manager) ended(o opening, instead bool, err error, late bool) {
	how := SignInDone
	switch {
	case err == nil && instead:
		how = SignInPassword
	case err == nil:
	case errors.Is(err, ErrNoSignIn):
		how = ""
	case errors.Is(err, errSilent) || late:
		how = SignInSilent
	default:
		how = SignInRefused
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at := max(m.o.Now().Unix(), m.openings[o].at+1)
	delete(m.openings, o)
	if how == "" {
		return
	}
	for len(m.openings) >= maxOpenings {
		var first opening
		for k, x := range m.openings {
			if had, ok := m.openings[first]; !ok || x.at < had.at {
				first = k
			}
		}
		delete(m.openings, first)
	}
	m.openings[o] = openingEnd{how, at}
}

func (m *Manager) forgetOpenings(app string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.openings, func(o opening, _ openingEnd) bool { return o.app == app })
}

// ownersKept is how the owner gets in. secret is the name of the password among those of the app.
type ownersKept struct{ login, password, secret string }

func (m *Manager) ownersID(ctx context.Context, app string) (string, error) {
	rows, err := m.o.Store.Q.ServerAppSecrets(ctx, app)
	for _, r := range rows {
		if r.Name == ownersSecret {
			return r.Secret, err
		}
	}
	return "", err
}

// owners is what the owner or a claim kept, else the account of the file. ErrNoSignIn: neither is there. A password that is
// kept for a claim without an end is none yet.
func (m *Manager) owners(ctx context.Context, app string, p spec.Plan) (ownersKept, error) {
	row, err := m.o.Store.Q.ServerAppGet(ctx, app)
	if err != nil {
		return ownersKept{}, err
	}
	have, _, err := m.values(ctx, app)
	if err != nil {
		return ownersKept{}, err
	}
	if row.OwnedAt > 0 && have[ownersSecret] != "" {
		return ownersKept{row.OwnerLogin, have[ownersSecret], ownersSecret}, nil
	}
	if p.Admin != nil {
		for _, s := range p.Secrets {
			if s.Ref == p.Admin.Password && have[s.Name] != "" {
				return ownersKept{p.Admin.Login, have[s.Name], s.Name}, nil
			}
		}
	}
	return ownersKept{}, ErrNoSignIn
}

func (m *Manager) keepOwners(ctx context.Context, p spec.Plan, login, password string) error {
	old, err := m.ownersID(ctx, p.App)
	if err != nil {
		return err
	}
	s := secrets.Secret{Kind: secrets.KindPassword, Name: textcap.Line(cmp.Or(p.Title, p.App), 80), Username: login, Value: password, Private: true}
	id, err := m.o.Secrets.Put(ctx, old, s)
	if old != "" && errors.Is(err, secrets.ErrNotFound) {
		id, err = m.o.Secrets.Put(ctx, "", s)
	}
	if err != nil {
		return err
	}
	_, err = m.o.Store.Q.ServerAppOwnerLoginSet(ctx, db.ServerAppOwnerLoginSetParams{OwnerLogin: login, ID: p.App})
	if err == nil {
		err = m.o.Store.Q.ServerAppSecretPut(ctx, db.ServerAppSecretPutParams{App: p.App, Name: ownersSecret, Secret: id})
	}
	if err != nil && id != old {
		err = errors.Join(err, m.o.Secrets.Delete(context.WithoutCancel(ctx), id))
	}
	return err
}

func (m *Manager) dropOwners(ctx context.Context, app string) error {
	id, err := m.ownersID(ctx, app)
	if err != nil || id == "" {
		return err
	}
	_, err = m.o.Store.Q.ServerAppSecretDelete(ctx, db.ServerAppSecretDeleteParams{App: app, Name: ownersSecret})
	return errors.Join(err, m.o.Secrets.Delete(ctx, id))
}

func (m *Manager) SignIn(ctx context.Context, app, session string) (ServerAppSignIn, error) {
	r, t, err := m.enters(ctx, app)
	if err != nil {
		return ServerAppSignIn{}, err
	}
	m.mu.Lock()
	last := m.openings[opening{app, session}]
	m.mu.Unlock()
	on, err := m.oneSignInOn(ctx, app)
	if err != nil {
		return ServerAppSignIn{}, err
	}
	out := ServerAppSignIn{Always: on || r.EnterAlways == 1, Last: last.how, At: last.at}
	out.Takes = t.Enter != nil || m.fileOfPack(ctx, app, r.runs.Tree) == nil
	if !out.Takes || t.Enter != nil && m.o.Dial == nil {
		out.Frame = t.Enter != nil && t.Enter.Frame
		return out, nil
	}
	k, err := m.owners(ctx, app, r.runs.plan)
	if t.Enter == nil {
		if errors.Is(err, ErrNoSignIn) {
			err = nil
		}
		// An agent can still find the way in for it, without seeing it.
		out.Login, out.Secret = k.login, k.secret
		return out, err
	}
	out.Frame = t.Enter.Frame
	if err == nil {
		out.Known, out.Login, out.Secret = true, k.login, k.secret
		return out, nil
	}
	if !errors.Is(err, ErrNoSignIn) {
		return ServerAppSignIn{}, err
	}
	if r.OwnedAt == 0 && claims(r.runs.plan, t) {
		out.Known, out.Makes, out.Login = true, true, cmp.Or(t.Enter.Login, ownersLogin)
	}
	return out, nil
}

func (m *Manager) ChangeSignIn(ctx context.Context, app, session string, in ServerAppSignInChange) (ServerAppSignIn, error) {
	login := strings.TrimSpace(in.Login)
	if (login == "") != (in.Password == "") || !utf8.ValidString(login+in.Password) || strings.ContainsFunc(login, unicode.IsControl) || strings.ContainsRune(in.Password, 0) {
		return ServerAppSignIn{}, ErrInvalid
	}
	r, t, err := m.enters(ctx, app)
	if err != nil {
		return ServerAppSignIn{}, err
	}
	if login != "" {
		if t.Enter == nil && m.fileOfPack(ctx, app, r.runs.Tree) != nil {
			return ServerAppSignIn{}, ErrState
		}
		k := knownOf(r.ServerApp, r.runs.plan)
		if k != nil && in.Password == k.Password {
			return ServerAppSignIn{}, ErrKnown
		}
		m.claiming.Lock()
		err := m.keepOwners(ctx, r.runs.plan, login, in.Password)
		if err == nil {
			_, err = m.o.Store.Q.ServerAppOwnedSet(ctx, db.ServerAppOwnedSetParams{OwnedAt: m.o.Now().Unix(), ID: app})
		}
		if err == nil && k != nil && (k.Login == "" || k.Login == login) {
			err = m.knownChanged(ctx, app)
		}
		m.claiming.Unlock()
		if err != nil {
			return ServerAppSignIn{}, err
		}
		m.forgetOpenings(app)
		m.accountKnown(ctx, app)
	}
	if in.Always != nil {
		always := int64(0)
		if *in.Always {
			always = 1
		}
		if _, err := m.o.Store.Q.ServerAppEnterAlwaysSet(ctx, db.ServerAppEnterAlwaysSetParams{EnterAlways: always, ID: app}); err != nil {
			return ServerAppSignIn{}, err
		}
	}
	m.ring()
	return m.SignIn(ctx, app, session)
}
