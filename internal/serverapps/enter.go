package serverapps

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// enterFor is how long somebody who opens an app waits for its sign-in at most.
const enterFor = 20 * time.Second

// ErrNoSignIn: Popcan cannot sign this person in to the app, so they do it themselves.
var ErrNoSignIn = errors.New("serverapps: no sign-in is known for this person")

// Visit is a browser that opens an app from the panel. Person is empty for the owner.
type Visit struct {
	Person string
	// Session is the hash of the session of the panel. Only what is made of it reaches the app. Popcan's own look has none, and
	// Enter takes nobody without one.
	Session string
	// Once is the yes of the owner to this opening, for an app they are not signed in to every time.
	Once   bool
	Client string
	Agent  string
	// Cookie is what the browser already has of the app.
	Cookie  string
	Address string
}

// Entry is what the browser gets: the cookies the app set, and the keys its page looks for in the storage of the browser.
type Entry struct {
	Cookies []string
	Store   map[string]string
	// instead says that the sign-in with Popcan did not work and the password was used.
	instead bool
}

// Frames says whether the page of an app works inside the panel.
func (m *Manager) Frames(ctx context.Context, app string) bool {
	_, t, err := m.enters(ctx, app)
	return err == nil && t.Enter != nil && t.Enter.Frame
}

// enters is the plan that runs with what is known of the sign-in of its app, which may be nothing.
func (m *Manager) enters(ctx context.Context, app string) (record, shelf.Test, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return record{}, shelf.Test{}, err
	}
	if r.runs == nil || r.runs.plan.Web == nil {
		return record{}, shelf.Test{}, ErrNotFound
	}
	from := m.fileOfPack(ctx, app, r.runs.Tree)
	if from == nil {
		return r, m.keptRecipe(ctx, r), nil
	}
	return r, from.pack.Test, nil
}

// login is the sign-in of this person alone: the owner's is never taken for a member.
func (m *Manager) login(ctx context.Context, app string, p spec.Plan, person string) (login, password string, err error) {
	if person == "" {
		if p.Admin == nil {
			m.claiming.Lock()
			defer m.claiming.Unlock()
		}
		k, err := m.owners(ctx, app, p)
		return k.login, k.password, err
	}
	l, err := found(m.o.Store.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: person, App: app}))
	if errors.Is(err, ErrNotFound) {
		return "", "", ErrNoSignIn
	}
	if err != nil {
		return "", "", err
	}
	if l.GoodAt < 0 {
		return "", "", ErrNoSignIn
	}
	password, err = m.o.Secrets.Value(ctx, l.Secret, reader)
	return l.Login, password, err
}

// claims says whether an app with this recipe belongs to whoever signs up first, or comes with an account everybody can read
// the password of.
func claims(p spec.Plan, t shelf.Test) bool {
	return t.Enter != nil && len(t.First) > 0 && (p.First == spec.FirstSignup || t.Enter.Login != "")
}

// claim makes the owner's account in such an app or takes that account over. An app that somebody owns already could make a
// second account of it, so what it said is kept and it is not asked again. The password is kept before it is sent, since an
// account nobody has the password of is worse than a password without an account. Without an answer the next opening goes on
// with the same one.
func (m *Manager) claim(ctx context.Context, app string, r record, t shelf.Test, v Visit) (login, password string, err error) {
	p := r.runs.plan
	if v.Person != "" || !claims(p, t) {
		return "", "", ErrNoSignIn
	}
	m.claiming.Lock()
	defer m.claiming.Unlock()
	row, err := m.o.Store.Q.ServerAppGet(ctx, app)
	if err != nil {
		return "", "", err
	}
	if row.OwnedAt > 0 {
		k, err := m.owners(ctx, app, p)
		return k.login, k.password, err
	}
	have, _, err := m.values(ctx, app)
	if err != nil {
		return "", "", err
	}
	login, password = row.OwnerLogin, have[ownersSecret]
	again := password != ""
	if !again {
		login, password = cmp.Or(t.Enter.Login, ownersLogin), rand.Text()
		if err := m.keepOwners(ctx, p, login, password); err != nil {
			return "", "", err
		}
	}
	goes := func(steps []shelf.Request) error {
		_, err := m.enter(ctx, app, *p.Web, v.Address, r.InnerHost, steps, m.words(app, v, login, password), visitor{client: v.Client, agent: v.Agent})
		return err
	}
	err = goes(t.First)
	if again && err != nil || errors.Is(err, errSilent) {
		if in := goes(stepsOf(t)); in == nil || errors.Is(in, errSilent) {
			err = in
		}
	}
	if errors.Is(err, errSilent) {
		return "", "", err
	}
	late := context.WithoutCancel(ctx)
	if err != nil {
		if dropped := m.dropOwners(late, app); dropped != nil {
			return "", "", dropped
		}
		err = ErrNoSignIn
	}
	_, noted := m.o.Store.Q.ServerAppOwnedSet(late, db.ServerAppOwnedSetParams{OwnedAt: m.o.Now().Unix(), ID: app})
	return login, password, errors.Join(err, noted)
}

func stepsOf(t shelf.Test) []shelf.Request {
	if len(t.Enter.Steps) > 0 {
		return t.Enter.Steps
	}
	return t.SignIn
}

func (m *Manager) words(app string, v Visit, login, password string) map[string]string {
	device := sha256.Sum256([]byte("device\n" + app + "\n" + v.Session))
	words := map[string]string{
		"login": login, "password": password, "address": v.Address, "device": hex.EncodeToString(device[:16]), "now": strconv.FormatInt(m.o.Now().UnixMilli(), 10), "role": "admin",
	}
	if v.Person != "" {
		words["role"] = "regular"
	}
	return words
}

// Enter signs a person in to an app as a new browser would, and hands over the session the app made. A session the browser
// has already goes on where the recipe says how to see that.
func (m *Manager) Enter(ctx context.Context, app string, v Visit) (Entry, error) {
	if v.Session == "" {
		return Entry{}, ErrNoSignIn
	}
	within, done := context.WithTimeout(ctx, enterFor)
	defer done()
	e, err := m.signIn(within, app, v)
	if v.Person == "" && ctx.Err() == nil {
		m.ended(opening{app, v.Session}, e.instead, err, within.Err() != nil)
	}
	return e, err
}

func (m *Manager) signIn(ctx context.Context, app string, v Visit) (Entry, error) {
	if m.o.Dial == nil {
		return Entry{}, ErrNoSignIn
	}
	r, t, err := m.enters(ctx, app)
	if err != nil {
		return Entry{}, err
	}
	on, err := m.oneSignInOn(ctx, app)
	if err != nil {
		return Entry{}, err
	}
	if !on {
		return m.entersByRecipe(ctx, app, r, t, v)
	}
	began := m.o.Now().Unix()
	within, done := context.WithTimeout(ctx, enterFor/2)
	defer done()
	out, failed := m.arranger.open(within, app, v)
	if failed == nil || ctx.Err() != nil {
		return out, failed
	}
	v.Once = true
	out, err = m.entersByRecipe(ctx, app, r, t, v)
	if errors.Is(err, errRefused) && m.makesAgain(ctx, r, t, v, began) == nil {
		out, err = m.entersByRecipe(ctx, app, r, t, v)
	}
	if errors.Is(failed, ErrNoSignIn) {
		return out, err
	}
	m.warn(ctx, "the sign-in with Popcan did not work, so the password was used where there is one", app, failed)
	if errors.Is(err, ErrNoSignIn) {
		err = failed
	}
	out.instead = err == nil
	return out, err
}

// oneSignInOn says that everybody is signed in to an app without a question.
func (m *Manager) oneSignInOn(ctx context.Context, app string) (bool, error) {
	is, err := m.arranger.state(ctx, app)
	return is != nil && is.State == OneSignInOn, err
}

func (m *Manager) entersByRecipe(ctx context.Context, app string, r record, t shelf.Test, v Visit) (Entry, error) {
	e := t.Enter
	if e == nil {
		return Entry{}, ErrNoSignIn
	}
	if v.Person == "" && !v.Once && r.EnterAlways == 0 {
		return Entry{}, ErrNoSignIn
	}
	p := r.runs.plan
	login, password, err := m.login(ctx, app, p, v.Person)
	if errors.Is(err, ErrNoSignIn) {
		if login, password, err = m.claim(ctx, app, r, t, v); err == nil {
			m.accountKnown(ctx, app)
		}
	}
	if err != nil {
		return Entry{}, err
	}
	words := m.words(app, v, login, password)
	b := visitor{client: v.Client, agent: v.Agent}
	if e.Alive != nil && v.Cookie != "" {
		b.cookie = v.Cookie
		if fresh, err := m.enter(ctx, app, *p.Web, v.Address, r.InnerHost, []shelf.Request{*e.Alive}, words, b); err == nil {
			return Entry{Cookies: fresh}, nil
		}
		b.cookie = ""
	}
	set, err := m.enter(ctx, app, *p.Web, v.Address, r.InnerHost, stepsOf(t), words, b)
	if err != nil {
		return Entry{}, err
	}
	out := Entry{Cookies: set, Store: map[string]string{}}
	fill := filled(words)
	for name, value := range e.Store {
		out.Store[name] = fill(value)
	}
	for name, value := range e.Cookies {
		out.Cookies = append(out.Cookies, (&http.Cookie{Name: name, Value: url.PathEscape(fill(value)), Path: "/"}).String())
	}
	if out.tells(password) {
		return Entry{}, errTells
	}
	if v.Person == "" {
		m.ownerGotIn(ctx, app)
	}
	return out, nil
}

// errTells: an app that answers with the password it was sent would bring it into the browser.
var errTells = errors.New("serverapps: the app put the password into its session")

// shortestTold: a shorter password stands in a long token by chance.
const shortestTold = 8

func (e Entry) tells(password string) bool {
	given := append(slices.Collect(maps.Values(e.Store)), e.Cookies...)
	forms := []string{password, url.QueryEscape(password), url.PathEscape(password), base64.StdEncoding.EncodeToString([]byte(password))}
	return len(password) >= shortestTold && slices.ContainsFunc(given, func(x string) bool {
		return slices.ContainsFunc(forms, func(p string) bool { return strings.Contains(x, p) })
	})
}

// filled fills in what a sign-in may keep. The password is not part of it.
func filled(words map[string]string) func(string) string {
	pairs := []string{}
	for k, x := range words {
		if k != "password" {
			pairs = append(pairs, "{"+k+"}", x)
		}
	}
	return strings.NewReplacer(pairs...).Replace
}

// visitor is the browser a sign-in is made for. The zero one is Popcan's own try.
type visitor struct{ client, agent, cookie string }

func (v visitor) heads() map[string]string {
	out := map[string]string{}
	if v.agent != "" {
		out["User-Agent"] = v.agent
	}
	if v.cookie != "" {
		out["Cookie"] = v.cookie
	}
	return out
}
