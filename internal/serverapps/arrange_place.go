package serverapps

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// arranged is the plan that runs with what is kept of its sign-in, which may be nothing.
func (a arrangement) arranged(ctx context.Context, app string) (record, *db.ServerAppSignIn, error) {
	r, err := a.m.find(ctx, app)
	if err != nil {
		return record{}, nil, err
	}
	row, err := some(a.m.o.Store.Q.ServerAppSignInGet(ctx, app))
	return r, row, err
}

// place keeps the form of the last arrangement for an app that lost its block: its data still sends people to Popcan.
func (a arrangement) place(ctx context.Context, app string) (oidc.Place, error) {
	r, row, err := a.arranged(ctx, app)
	switch {
	case errors.Is(err, ErrNotFound), err == nil && (r.runs == nil || row == nil || row.BegunAt <= 0):
		return oidc.Place{}, oidc.ErrOff
	case err != nil:
		return oidc.Place{}, err
	}
	s := r.runs.plan.OneSignIn
	if s == nil || s.Way != spec.WayOIDC {
		return oidc.Place{Form: row.Form}, nil
	}
	return oidc.Place{Form: s.Form, Back: slices.Clone(s.Back), Fixed: s.Fixed, On: row.Open == 1}, nil
}

func (a arrangement) asksPopcan(ctx context.Context, app string) (bool, error) {
	r, row, err := a.arranged(ctx, app)
	if err != nil || row == nil || r.runs != nil && r.runs.plan.OneSignIn != nil && r.runs.plan.OneSignIn.Way == spec.WayAccounts {
		return false, err
	}
	return row.BegunAt > 0 && OneSignInState(row.State) != OneSignInOwn, nil
}

func (a arrangement) restored(ctx context.Context, app string, copied int64) error {
	r, err := a.m.find(ctx, app)
	if err != nil {
		return err
	}
	makes := r.runs != nil && r.runs.plan.OneSignIn != nil && r.runs.plan.OneSignIn.Way == spec.WayAccounts
	err = a.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.ServerAppSignInRestored(ctx, db.ServerAppSignInRestoredParams{App: app, Copied: copied}); err != nil {
			return err
		}
		if _, err := q.ServerAppSettingsRestored(ctx, db.ServerAppSettingsRestoredParams{App: app, Copied: copied}); err != nil {
			return err
		}
		if makes {
			_, err := q.PersonLoginsUnmade(ctx, db.PersonLoginsUnmadeParams{App: app, Copied: copied})
			return err
		}
		_, err := q.PersonLoginsRestored(ctx, db.PersonLoginsRestoredParams{App: app, Copied: copied})
		return err
	})
	if err == nil && a.m.o.OneSignIn != nil {
		a.m.o.OneSignIn.End(app)
	}
	if err == nil && r.runs != nil {
		err = a.m.waysAgain(ctx, app, r.runs.plan)
	}
	return err
}

func (a arrangement) state(ctx context.Context, app string) (*ServerAppOneSignIn, error) {
	r, row, err := a.arranged(ctx, app)
	if err != nil || r.runs == nil {
		return nil, err
	}
	p := r.runs.plan
	if p.OneSignIn == nil && len(p.Settings) == 0 {
		return nil, nil
	}
	out := &ServerAppOneSignIn{NotJoined: []string{}, Settings: []ServerAppSetting{}}
	if row != nil {
		out.State, out.Code, out.Step, out.At = OneSignInState(row.State), row.Code, Step(row.Step), row.At
	}
	rows, err := a.m.o.Store.Q.ServerAppSettingsOf(ctx, app)
	if err != nil {
		return nil, err
	}
	for _, s := range p.Settings {
		one := ServerAppSetting{Name: s.Name, Says: s.Says, State: SettingWanted}
		if i := slices.IndexFunc(rows, func(r db.ServerAppSetting) bool { return r.Name == s.Name }); i >= 0 {
			one.State, out.At = ServerAppSettingState(rows[i].State), max(out.At, rows[i].At)
		}
		out.Settings = append(out.Settings, one)
	}
	if out.Members, err = a.m.opensForOthers(ctx, app); err != nil {
		return nil, err
	}
	s := p.OneSignIn
	if s == nil {
		return out, nil
	}
	out.Way = s.Way
	out.Open = row != nil && row.Open == 1 && s.Way == spec.WayOIDC && r.Machine == ""
	if p.Web != nil && s.Form != "" {
		at, err := a.m.addressOf(ctx, app)
		if err != nil {
			return nil, err
		}
		if at != "" {
			out.Form = at + s.Form
		}
	}
	if row != nil && (row.OnAt > 0 || s.Way == spec.WayAccounts) {
		out.NotJoined, err = a.notJoined(ctx, app, s.Way)
	}
	return out, err
}

func (a arrangement) notJoined(ctx context.Context, app string, way spec.SignInWay) ([]string, error) {
	out := []string{}
	all, err := a.m.o.Store.Q.PersonLoginsOfApp(ctx, app)
	if err != nil {
		return nil, err
	}
	for _, l := range all {
		if !countsAsUnjoined(way, l) {
			continue
		}
		p, err := a.m.o.Store.Q.PersonGet(ctx, l.Person)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Name)
	}
	return out, nil
}

// open signs somebody in as the app would, at the address it was set up with. A person whose account is not joined goes by
// the recipe: the app would make a second one for them.
func (a arrangement) open(ctx context.Context, app string, v Visit) (Entry, error) {
	m := a.m
	if m.o.Dial == nil || m.o.OneSignIn == nil {
		return Entry{}, ErrNoSignIn
	}
	r, t, err := m.enters(ctx, app)
	if err != nil {
		return Entry{}, err
	}
	row, err := some(m.o.Store.Q.ServerAppSignInGet(ctx, app))
	if err != nil {
		return Entry{}, err
	}
	s := r.runs.plan.OneSignIn
	if s != nil && s.Way == spec.WayAccounts && row != nil {
		return Entry{}, a.account(ctx, r, t, *row, v)
	}
	if s == nil || s.Way != spec.WayOIDC || row == nil || row.Open == 0 || row.Address == "" || r.Machine != "" {
		return Entry{}, ErrNoSignIn
	}
	login := ""
	if v.Person != "" {
		l, err := some(m.o.Store.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: v.Person, App: app}))
		if err != nil {
			return Entry{}, err
		}
		if l != nil && l.GoodAt <= 0 {
			return Entry{}, ErrNoSignIn
		}
		if l != nil {
			login = l.Login
		}
	} else if k, err := m.owners(ctx, app, r.runs.plan); err == nil {
		login = k.login
	}
	// The recipe comes after this one and needs time too.
	ctx, done := context.WithTimeout(ctx, enterFor/2)
	defer done()
	b := visitor{client: v.Client, agent: v.Agent}
	if t.Enter != nil && t.Enter.Alive != nil && v.Cookie != "" {
		b.cookie = v.Cookie
		if fresh, err := m.enter(ctx, app, *r.runs.plan.Web, v.Address, r.InnerHost, []shelf.Request{*t.Enter.Alive}, m.words(app, v, login, ""), b); err == nil {
			return Entry{Cookies: fresh}, nil
		}
		b.cookie = ""
	}
	g, err := m.round(ctx, r, row.Address, row.Address, oidc.Who{Person: v.Person, Session: v.Session}, oidc.Opening, b)
	if err != nil {
		return Entry{}, err
	}
	defer g.leave()
	return g.entry(*s, m.secretOf(app))
}

func (m *Manager) secretOf(app string) string {
	_, secret := m.o.OneSignIn.Client(app)
	return secret
}

// entry is what the browser gets of a round, and never the secret of the app.
func (s *session) entry(in spec.OneSignIn, secret string) (Entry, error) {
	out, fill := Entry{Cookies: s.set, Store: map[string]string{}}, fillWith(s.words)
	for name, value := range in.Store {
		out.Store[name] = fill(value)
	}
	for name, value := range in.Cookies {
		out.Cookies = append(out.Cookies, (&http.Cookie{Name: name, Value: url.PathEscape(fill(value)), Path: "/"}).String())
	}
	if out.tells(secret) {
		return Entry{}, errTells
	}
	return out, nil
}
