package serverapps

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"maps"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// What good_at says of a login Popcan gave somebody whose account in the app is not there.
const (
	loginToMake = -1
	// loginTaken: the app did not make it, and lets nobody in with its password. Somebody made one of this name by hand.
	loginTaken = -2
)

var errNoAccount = errors.New("serverapps: the app makes no account for this person")

// accounts is the way of an app that knows nothing of Popcan: each person gets an account when they first open it.
func (x *arranging) accounts(ctx context.Context) error {
	if err := x.shut(ctx); err != nil {
		return err
	}
	if err := x.m.at(x.outer, x.w.step, "during"); err != nil {
		return err
	}
	return x.say(OneSignInOn, "", "")
}

// makes makes the account of a person in such an app unless it is there. Login and password are kept before the app hears
// of them, so a try that was cut off goes on with the same.
func (x *arranging) makes(ctx context.Context, v Visit) error {
	is := func() (*db.PeopleLogin, error) {
		return some(x.m.o.Store.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: v.Person, App: x.w.app}))
	}
	l, err := is()
	if err != nil || l != nil && l.GoodAt >= 0 {
		return err
	}
	leave, err := x.m.locks.take(ctx, "account "+x.w.app)
	if err != nil {
		return err
	}
	defer leave()
	if l, err = is(); err != nil || l != nil && l.GoodAt >= 0 {
		return err
	}
	who, err := found(x.m.o.Store.Q.PersonGet(ctx, v.Person))
	if err != nil {
		return err
	}
	password := ""
	if l != nil {
		password, err = x.m.o.Secrets.Value(ctx, l.Secret, reader)
		if errors.Is(err, secrets.ErrNotFound) {
			_, err = x.m.o.Store.Q.PersonLoginDelete(ctx, db.PersonLoginDeleteParams{Person: l.Person, App: l.App})
			l = nil
		}
		if err != nil {
			return err
		}
	}
	if l == nil {
		password = rand.Text()
		if l, err = x.newLogin(ctx, who, password); err != nil {
			return err
		}
	}
	good, err := x.makesAs(ctx, v, who.Name, *l, password)
	if good != 0 {
		_, noted := x.m.o.Store.Q.PersonLoginMade(context.WithoutCancel(ctx), db.PersonLoginMadeParams{GoodAt: good, Person: l.Person, App: l.App, Secret: l.Secret})
		err = errors.Join(err, noted)
		x.m.ring()
	}
	return err
}

// newLogin keeps the login somebody will have. ErrNoSignIn: they may not open the app any more.
func (x *arranging) newLogin(ctx context.Context, who db.Person, password string) (*db.PeopleLogin, error) {
	lasting := who.Login
	if lasting == "" && x.m.o.Lasting != nil {
		var err error
		if lasting, err = x.m.o.Lasting(ctx, who.ID); err != nil {
			return nil, err
		}
	}
	if lasting == "" {
		return nil, ErrNoSignIn
	}
	login, _, err := x.m.LoginAt(ctx, x.w.app, who.ID, lasting, false)
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	id, err := x.m.o.Secrets.Put(ctx, "", secrets.Secret{
		Kind: secrets.KindPassword, Name: textcap.Line(cmp.Or(x.p.Title, x.w.app), 80) + ", " + who.Name, Username: login, Value: password, Private: true,
	})
	if err != nil {
		return nil, err
	}
	n, err := x.m.o.Store.Q.PersonLoginMake(ctx, db.PersonLoginMakeParams{Person: who.ID, App: x.w.app, Login: login, Secret: id})
	if err == nil && n == 0 {
		err = ErrNoSignIn
	}
	if err != nil {
		return nil, errors.Join(err, x.m.o.Secrets.Delete(ctx, id))
	}
	return &db.PeopleLogin{Person: who.ID, App: x.w.app, Login: login, Secret: id, GoodAt: loginToMake}, nil
}

// makesAs asks the app for the account. good is what becomes of the login, 0 when nobody can say yet.
func (x *arranging) makesAs(ctx context.Context, v Visit, name string, l db.PeopleLogin, password string) (good int64, err error) {
	o, err := x.owner(ctx, v.Address)
	if errors.Is(err, errRefused) || errors.Is(err, ErrNoSignIn) {
		return 0, errors.Join(err, x.say(OneSignInWaits, CodeOneAccount, ""))
	}
	if err != nil {
		return 0, err
	}
	defer o.leave()
	o.words = x.wordsOf(ctx, o.words, v.Address, l)
	o.words["ownerpassword"], o.words["password"], o.words["name"] = o.words["password"], password, name
	o.given = append(o.given, "ownerpassword", "name")
	made := o.run(ctx, x.p.OneSignIn.Person)
	if made == nil {
		return x.now(), nil
	}
	if ctx.Err() != nil || errors.Is(made, errSilent) {
		return 0, made
	}
	// It may be there from a try that was cut off. Only then the app takes this password.
	s, err := x.m.byRecipe(ctx, x.r, x.t, Visit{Person: v.Person, Address: v.Address}, l.Login, password, nil)
	switch {
	case err == nil:
		s.leave()
		return x.now(), nil
	case ctx.Err() != nil || errors.Is(err, errSilent):
		return 0, err
	}
	return loginTaken, errors.Join(errNoAccount, made)
}

// wordsOf are the words of a session of the owner for the account of somebody else.
func (x *arranging) wordsOf(ctx context.Context, words map[string]string, address string, l db.PeopleLogin) map[string]string {
	out := maps.Clone(words)
	maps.Copy(out, x.m.popcanWords(ctx, x.w.app, address, x.row.Address, oidc.Who{Person: l.Person}))
	out["login"] = l.Login
	return out
}

// account is what becomes of an opening by somebody else than the owner. ErrNoSignIn: their account is there, use the recipe.
func (a arrangement) account(ctx context.Context, r record, t shelf.Test, row db.ServerAppSignIn, v Visit) error {
	if v.Person == "" || OneSignInState(row.State) != OneSignInOn || t.Enter == nil {
		return ErrNoSignIn
	}
	x := &arranging{m: a.m, w: &work{m: a.m, app: r.ID}, r: r, t: t, p: r.runs.plan, row: row, outer: context.WithoutCancel(ctx)}
	if err := x.makes(ctx, v); err != nil {
		return err
	}
	return ErrNoSignIn
}

func countsAsUnjoined(way spec.SignInWay, l db.PeopleLogin) bool {
	if way == spec.WayAccounts {
		return l.GoodAt == loginTaken
	}
	return l.GoodAt <= 0
}

// passwordsOfPeople are those an app may write into its log, since it heard them from Popcan.
func (m *Manager) passwordsOfPeople(ctx context.Context, app string) ([]string, error) {
	all, err := m.o.Store.Q.PersonLoginsOfApp(ctx, app)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, l := range all {
		v, err := m.o.Secrets.Value(ctx, l.Secret, reader)
		if errors.Is(err, secrets.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
