package serverapps

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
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
	note := func(good int64) error {
		defer x.m.ring()
		_, err := x.m.o.Store.Q.PersonLoginMade(context.WithoutCancel(ctx), db.PersonLoginMadeParams{GoodAt: good, Person: l.Person, App: l.App, Secret: l.Secret})
		return err
	}
	taken := l.GoodAt == store.LoginTaken
	if taken {
		// The name may be free now. Cut off behind that, the account would be there and nobody would try its password.
		if err := note(store.LoginToMake); err != nil {
			return err
		}
	}
	good, err := x.makesAs(ctx, v, who.Name, *l, password, taken)
	if good != 0 {
		err = errors.Join(err, note(good))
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
	return &db.PeopleLogin{Person: who.ID, App: x.w.app, Login: login, Secret: id, GoodAt: store.LoginToMake}, nil
}

// makesAs asks the app for the account. good is what becomes of the login, 0 when nobody can say yet. refused says that the
// app did not take this password before: another try would count against whoever has the account, and apps shut those.
func (x *arranging) makesAs(ctx context.Context, v Visit, name string, l db.PeopleLogin, password string, refused bool) (good int64, err error) {
	if refused {
		good = store.LoginTaken
	}
	o, err := x.owner(ctx, v.Address)
	if errors.Is(err, errRefused) || errors.Is(err, ErrNoSignIn) {
		return good, errors.Join(err, x.say(OneSignInWaits, CodeOneAccount, ""))
	}
	if err != nil {
		return good, err
	}
	defer o.leave()
	o.words = x.wordsOf(ctx, o.words, v.Address, l)
	o.words["ownerpassword"], o.words["password"], o.words["name"] = o.words["password"], password, name
	o.given = append(o.given, "ownerpassword", "name")
	before, after := aroundMaking(x.p.OneSignIn.Person)
	words := maps.Clone(o.words)
	asked := o.goes(ctx, before[:len(before)-1], words)
	if asked != nil && !errors.Is(asked, errSaysNo) {
		return good, asked
	}
	made := asked
	if made == nil {
		made = o.goes(ctx, before[len(before)-1:], words)
	}
	if made != nil {
		if ctx.Err() != nil || errors.Is(made, errSilent) {
			return 0, made
		}
		if refused {
			return store.LoginTaken, errors.Join(errNoAccount, made)
		}
		// It may be there from a try that was cut off. Only then the app takes this password.
		s, err := x.m.byRecipe(ctx, x.r, x.t, Visit{Person: v.Person, Address: v.Address}, l.Login, password, nil)
		switch {
		case err == nil:
			s.leave()
		case ctx.Err() != nil || errors.Is(err, errSilent) || errors.Is(err, errUnsure):
			return 0, err
		default:
			return store.LoginTaken, errors.Join(errNoAccount, made)
		}
	}
	// These may take rights from the new account, so it counts only once all of them are done.
	if err := o.goes(ctx, after, words); err != nil {
		return 0, err
	}
	return x.now(), nil
}

// aroundMaking parts the steps behind the one that makes the account, the first that changes anything.
func aroundMaking(steps []spec.Step) (before, after []spec.Step) {
	i := slices.IndexFunc(steps, func(q spec.Step) bool {
		return q.Run != nil || q.Merge != nil || q.Path != "" && q.Method != http.MethodGet && q.Method != http.MethodHead
	})
	if i < 0 {
		i = len(steps) - 1
	}
	return steps[:i+1], steps[i+1:]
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

// makesAgain is for an account Popcan made before this opening began and the app does not know any more, as after the owner
// deleted it there. The app refuses a second one where somebody only has another password now, and then all stays as it is.
func (m *Manager) makesAgain(ctx context.Context, r record, t shelf.Test, v Visit, began int64) error {
	if s := r.runs.plan.OneSignIn; v.Person == "" || s == nil || s.Way != spec.WayAccounts {
		return ErrNoSignIn
	}
	row, err := m.signInRow(ctx, r.ID)
	if err != nil {
		return err
	}
	l, err := found(m.o.Store.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: v.Person, App: r.ID}))
	if err != nil {
		return err
	}
	if l.GoodAt <= 0 || l.GoodAt >= began || OneSignInState(row.State) != OneSignInOn {
		return ErrNoSignIn
	}
	who, err := m.o.Store.Q.PersonGet(ctx, v.Person)
	if err != nil {
		return err
	}
	leave, err := m.locks.take(ctx, "account "+r.ID)
	if err != nil {
		return err
	}
	defer leave()
	password, err := m.o.Secrets.Value(ctx, l.Secret, reader)
	if err != nil {
		return err
	}
	x := &arranging{m: m, w: &work{m: m, app: r.ID}, r: r, t: t, p: r.runs.plan, row: row, outer: context.WithoutCancel(ctx)}
	_, err = x.makesAs(ctx, v, who.Name, l, password, true)
	return err
}

func countsAsUnjoined(way spec.SignInWay, l db.PeopleLogin) bool {
	if way == spec.WayAccounts {
		return l.GoodAt == store.LoginTaken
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
