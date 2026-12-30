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

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// enterFor is how long somebody who opens an app waits for its sign-in at most.
const enterFor = 20 * time.Second

// ErrNoSignIn: Popcan cannot sign this person in to the app, so they do it themselves.
var ErrNoSignIn = errors.New("serverapps: no sign-in is known for this person")

// Visit is a browser that opens an app from the panel. Person is empty for the owner.
type Visit struct {
	Person string
	// Session is the hash of the session of the panel. Only what is made of it reaches the app.
	Session string
	Client  string
	Agent   string
	// Cookie is what the browser already has of the app.
	Cookie  string
	Address string
}

// Entry is what the browser gets: the cookies the app set, and the keys its page looks for in the storage of the browser.
type Entry struct {
	Cookies []string
	Store   map[string]string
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
	from := m.shelfOf(ctx, app, r.runs.Tree)
	if from == nil {
		return r, shelf.Test{}, nil
	}
	return r, m.o.Shelf.Test(from.app.Name), nil
}

// login is the sign-in of this person alone: the owner's is never taken for a member.
func (m *Manager) login(ctx context.Context, app string, p spec.Plan, e *shelf.Enter, person string) (login, password string, err error) {
	if person != "" {
		l, err := found(m.o.Store.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: person, App: app}))
		if errors.Is(err, ErrNotFound) {
			return "", "", ErrNoSignIn
		}
		if err != nil {
			return "", "", err
		}
		password, err = m.o.Secrets.Value(ctx, l.Secret, reader)
		return l.Login, password, err
	}
	if p.Admin == nil {
		m.claiming.Lock()
		defer m.claiming.Unlock()
		return m.claimed(ctx, app, e)
	}
	have, _, err := m.values(ctx, app)
	if err != nil {
		return "", "", err
	}
	for _, s := range p.Secrets {
		if s.Ref == p.Admin.Password && have[s.Name] != "" {
			return p.Admin.Login, have[s.Name], nil
		}
	}
	return "", "", ErrNoSignIn
}

const (
	// ownersLogin is the name the owner's account has in an app that belongs to whoever signs up first, and ownersSecret what
	// its password is kept as.
	ownersLogin  = "owner"
	ownersSecret = "popcan.owner"
)

func (m *Manager) claimed(ctx context.Context, app string, e *shelf.Enter) (login, password string, err error) {
	rows, err := m.o.Store.Q.ServerAppSecrets(ctx, app)
	if err != nil {
		return "", "", err
	}
	for _, r := range rows {
		if r.Name == ownersSecret {
			password, err = m.o.Secrets.Value(ctx, r.Secret, reader)
			return cmp.Or(e.Login, ownersLogin), password, err
		}
	}
	return "", "", ErrNoSignIn
}

// claim makes the owner's account in an app that belongs to whoever signs up first, or takes over the one everybody can read
// the password of. That is tried once: an app that somebody owns already could make a second account of it. The password is
// kept before it is sent, since an account nobody has the password of is worse than a password without an account.
func (m *Manager) claim(ctx context.Context, app string, r record, t shelf.Test, v Visit) error {
	p := r.runs.plan
	if v.Person != "" || len(t.First) == 0 || p.First != spec.FirstSignup && t.Enter.Login == "" {
		return ErrNoSignIn
	}
	m.claiming.Lock()
	defer m.claiming.Unlock()
	if _, _, err := m.claimed(ctx, app, t.Enter); err == nil || !errors.Is(err, ErrNoSignIn) {
		return err
	}
	if m.owned[app] {
		return ErrNoSignIn
	}
	login, password := cmp.Or(t.Enter.Login, ownersLogin), rand.Text()
	id, err := m.o.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: textcap.Line(p.Title, 80), Username: login, Value: password, Private: true})
	if err != nil {
		return err
	}
	late := context.WithoutCancel(ctx)
	if err := m.o.Store.Q.ServerAppSecretPut(ctx, db.ServerAppSecretPutParams{App: app, Name: ownersSecret, Secret: id}); err != nil {
		return errors.Join(err, m.o.Secrets.Delete(late, id))
	}
	words := map[string]string{"login": login, "password": password, "address": v.Address}
	_, err = m.enter(ctx, app, *p.Web, v.Address, r.InnerHost, t.First, words, visitor{client: v.Client, agent: v.Agent})
	if err == nil || errors.Is(err, errSilent) {
		return nil
	}
	if m.owned == nil {
		m.owned = map[string]bool{}
	}
	m.owned[app] = true
	_, dropped := m.o.Store.Q.ServerAppSecretDelete(late, db.ServerAppSecretDeleteParams{App: app, Name: ownersSecret})
	return errors.Join(ErrNoSignIn, dropped, m.o.Secrets.Delete(late, id))
}

// Enter signs a person in to an app as a new browser would, and hands over the session the app made. A session the browser
// has already goes on where the recipe says how to see that.
func (m *Manager) Enter(ctx context.Context, app string, v Visit) (Entry, error) {
	if m.o.Dial == nil {
		return Entry{}, ErrNoSignIn
	}
	ctx, done := context.WithTimeout(ctx, enterFor)
	defer done()
	r, t, err := m.enters(ctx, app)
	if err != nil {
		return Entry{}, err
	}
	e := t.Enter
	if e == nil {
		return Entry{}, ErrNoSignIn
	}
	p := r.runs.plan
	login, password, err := m.login(ctx, app, p, e, v.Person)
	if errors.Is(err, ErrNoSignIn) {
		if err = m.claim(ctx, app, r, t, v); err == nil {
			login, password, err = m.login(ctx, app, p, e, v.Person)
		}
	}
	if err != nil {
		return Entry{}, err
	}
	device := sha256.Sum256([]byte("device\n" + app + "\n" + v.Session))
	words := map[string]string{
		"login": login, "password": password, "address": v.Address, "device": hex.EncodeToString(device[:16]), "now": strconv.FormatInt(m.o.Now().UnixMilli(), 10), "role": "admin",
	}
	if v.Person != "" {
		words["role"] = "regular"
	}
	b := visitor{client: v.Client, agent: v.Agent}
	if e.Alive != nil && v.Cookie != "" {
		b.cookie = v.Cookie
		if fresh, err := m.enter(ctx, app, *p.Web, v.Address, r.InnerHost, []shelf.Request{*e.Alive}, words, b); err == nil {
			return Entry{Cookies: fresh}, nil
		}
		b.cookie = ""
	}
	steps := e.Steps
	if len(steps) == 0 {
		steps = t.SignIn
	}
	set, err := m.enter(ctx, app, *p.Web, v.Address, r.InnerHost, steps, words, b)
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
