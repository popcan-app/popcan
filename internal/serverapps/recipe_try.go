package serverapps

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxTriesAnHour = 20
	maxPagesAnHour = 60
	recipeFor      = 2 * time.Minute
	maxLeads       = 5
)

func webPage(w spec.Web) string { return w.Service + ":" + strconv.Itoa(w.Port) }

// keptRecipe is the sign-in an agent found and that worked at this very page, nothing otherwise.
func (m *Manager) keptRecipe(ctx context.Context, r record) shelf.Test {
	row, err := some(m.o.Store.Q.ServerAppRecipeGet(ctx, r.ID))
	if err != nil || row == nil || row.Page != webPage(*r.runs.plan.Web) {
		return shelf.Test{}
	}
	var x Recipe
	if json.Unmarshal([]byte(row.Recipe), &x) != nil {
		return shelf.Test{}
	}
	_, e, err := x.Enter(row.Frame == string(FactLikely))
	if err != nil {
		return shelf.Test{}
	}
	return shelf.Test{Enter: e}
}

// triedErr is how a try ended, as the agent may know it.
type triedErr struct{ RecipeTried }

func (e *triedErr) Error() string { return "serverapps: a recipe did not work: " + string(e.Code) }

func triedOf(err error) (RecipeTried, bool) {
	e, ok := errors.AsType[*triedErr](err)
	if !ok {
		return RecipeTried{}, false
	}
	return e.RecipeTried, true
}

// trying is one try of a sign-in at an app that runs.
type trying struct {
	m       *Manager
	app     string
	r       record
	web     spec.Web
	address string
	hide    *signin.Mask
	own     ownersKept
	known   *shelf.Known
}

func (m *Manager) runningPage(ctx context.Context, app string) (record, error) {
	r, err := m.find(ctx, app)
	switch {
	case err != nil:
		return record{}, err
	case r.runs == nil || State(r.State) != Running && State(r.State) != Starting:
		return record{}, ErrState
	case r.runs.plan.Web == nil:
		return record{}, ErrNoPage
	case m.o.Dial == nil:
		return record{}, ErrUnavailable
	}
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err == nil && last != nil && last.Status == string(JobRunning) && JobKind(last.Kind) != Copy {
		err = ErrBusy
	}
	return r, err
}

func (m *Manager) oftenOf(times map[string][]time.Time, app string, most int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := times[app]
	defer func() { times[app] = l }()
	return m.often(&l, most)
}

// SetupSignIn finds out how Popcan signs the owner in to an app, with the recipe of an agent or one of its own guess. Only
// what let the right password in and a wrong one not is kept, and what was kept before stays when nothing better works.
func (m *Manager) SetupSignIn(ctx context.Context, app string, r *Recipe, by By) (RecipeTried, error) {
	if r != nil {
		if err := r.Check(); err != nil {
			return RecipeTried{}, err
		}
	}
	at, err := m.runningPage(ctx, app)
	if err != nil {
		return RecipeTried{}, err
	}
	if from := m.fileOfPack(ctx, app, at.runs.Tree); from != nil {
		return RecipeTried{Code: TriedChecked}, nil
	}
	leave, ok := m.locks.try("sign-in:" + app)
	if !ok {
		return RecipeTried{}, ErrBusy
	}
	defer leave()
	if m.oftenOf(m.tries, app, maxTriesAnHour) != nil {
		return RecipeTried{Code: TriedOften}, nil
	}
	ctx, done := context.WithTimeout(ctx, recipeFor)
	defer done()
	t := &trying{m: m, app: app, r: at, web: *at.runs.plan.Web, address: m.o.Address(ctx, app), known: knownOf(at.ServerApp, at.runs.plan)}
	guessed := r == nil
	if guessed {
		if r, err = t.guess(ctx); err == nil {
			err = r.Check()
		}
	}
	frame := FactUnknown
	if err == nil {
		frame, err = t.whole(ctx, *r)
	}
	if out, ok := triedOf(err); ok {
		out.Guessed, out.Owned = guessed, t.owned()
		return out, nil
	}
	if errors.Is(err, ErrNoPage) {
		return RecipeTried{Code: TriedUnknown, Guessed: true, Owned: t.owned()}, nil
	}
	if _, refused := errors.AsType[*RecipeError](err); refused {
		return RecipeTried{Code: TriedUnknown, Guessed: true, Owned: t.owned()}, nil
	}
	if err != nil {
		return RecipeTried{}, err
	}
	r.First, r.Change = nil, nil
	b, err := json.Marshal(r)
	if err != nil {
		return RecipeTried{}, err
	}
	kept := map[FactState]string{FactLikely: string(FactLikely), FactFails: "no"}[frame]
	late := context.WithoutCancel(ctx)
	if err := m.o.Store.Q.ServerAppRecipePut(late, db.ServerAppRecipePutParams{App: app, Recipe: string(b), Page: webPage(t.web), Frame: kept, By: by.Label, WorkedAt: m.o.Now().Unix()}); err != nil {
		return RecipeTried{}, err
	}
	m.forgetOpenings(app)
	m.ring()
	return RecipeTried{Code: TriedWorked, Guessed: guessed, Owned: true, Frame: frame}, nil
}

// whole tries a wrong password, makes the account when nobody has one, and signs in. A wrong password is tried again after
// that, since an app without an account refuses everybody.
func (t *trying) whole(ctx context.Context, r Recipe) (FactState, error) {
	first, e, err := r.Enter(false)
	if err != nil {
		return "", err
	}
	login := r.Login
	if t.known != nil {
		login = cmp.Or(t.known.Login, login)
	}
	if err := t.account(ctx, login); err != nil {
		return "", err
	}
	if err := t.wrong(ctx, e.Steps); err != nil {
		return "", err
	}
	made := false
	if t.known != nil && !t.owned() {
		if err := t.changes(ctx, r.Change, e.Steps); err != nil {
			return "", err
		}
	} else if !t.owned() {
		if made, err = t.claim(ctx, first, e.Steps); err != nil {
			return "", err
		}
	}
	g, err := t.goes(ctx, PartSteps, e.Steps, t.own.password)
	if err != nil {
		return "", err
	}
	defer g.leave()
	if e.Alive != nil {
		if err := t.step(ctx, g, PartAlive, 1, *e.Alive, t.own.password); err != nil {
			return "", err
		}
	}
	if made {
		if err := t.wrong(ctx, e.Steps); err != nil {
			return "", err
		}
	}
	if t.known != nil && (t.known.Login == "" || t.known.Login == t.own.login) {
		if err := t.wrongAs(ctx, e.Steps, t.known.Password); err != nil {
			return "", err
		}
		if err := t.m.knownChanged(ctx, t.app); err != nil {
			return "", err
		}
	}
	entry := Entry{Cookies: g.set, Store: map[string]string{}}
	fill := filled(g.words)
	for name, value := range e.Store {
		entry.Store[name] = fill(value)
	}
	for name, value := range e.Cookies {
		entry.Cookies = append(entry.Cookies, name+"="+url.PathEscape(fill(value)))
	}
	if entry.tells(t.own.password) {
		return "", &triedErr{RecipeTried{Code: TriedTells, Part: PartEnd}}
	}
	if err := t.owns(ctx); err != nil {
		return "", err
	}
	return t.frame(ctx, g), nil
}

// account is what the try signs in with: the account of the owner, or a new one that is kept before anything is sent.
func (t *trying) account(ctx context.Context, login string) error {
	k, err := t.m.owners(ctx, t.app, t.r.runs.plan)
	if errors.Is(err, ErrNoSignIn) {
		k, err = t.newAccount(ctx, login)
	}
	if err != nil {
		return err
	}
	t.own = k
	have, _, err := t.m.values(ctx, t.app)
	if err != nil {
		return err
	}
	for name, v := range have {
		if len(v) < shortestTold {
			delete(have, name)
		}
	}
	have[ownersSecret+".now"] = k.password
	t.hide = hider(t.m.o.Now, have)
	return nil
}

// newAccount goes on with the password of an earlier try, since the app may have made its account with that.
func (t *trying) newAccount(ctx context.Context, login string) (ownersKept, error) {
	m := t.m
	m.claiming.Lock()
	defer m.claiming.Unlock()
	row, err := m.o.Store.Q.ServerAppGet(ctx, t.app)
	if err != nil {
		return ownersKept{}, err
	}
	have, _, err := m.values(ctx, t.app)
	if err != nil {
		return ownersKept{}, err
	}
	k := ownersKept{row.OwnerLogin, have[ownersSecret], ownersSecret}
	if k.password != "" && (login == "" || login == k.login) {
		return k, nil
	}
	if k.password == "" {
		k.password = rand.Text()
		if t.known != nil {
			// Such an app often has rules for a new password.
			k.password += "-z9"
		}
	}
	if k.login = login; login == "" {
		k.login = ownersLogin
	}
	return k, m.keepOwners(ctx, t.r.runs.plan, k.login, k.password)
}

func (t *trying) owned() bool { return t.own.secret != ownersSecret || t.r.OwnedAt > 0 }

func (t *trying) owns(ctx context.Context) error {
	if t.owned() {
		return nil
	}
	_, err := t.m.o.Store.Q.ServerAppOwnedSet(context.WithoutCancel(ctx), db.ServerAppOwnedSetParams{OwnedAt: t.m.o.Now().Unix(), ID: t.app})
	return err
}

// claim makes the account. One that an earlier try made without a word of it is found by signing in.
func (t *trying) claim(ctx context.Context, first, steps []shelf.Request) (made bool, err error) {
	if len(first) == 0 {
		return false, nil
	}
	g, err := t.goes(ctx, PartFirst, first, t.own.password)
	if err == nil {
		g.leave()
		return true, nil
	}
	g, in := t.goes(ctx, PartSteps, steps, t.own.password)
	if in != nil {
		return false, err
	}
	g.leave()
	return true, nil
}

// changes puts the password that was kept in place of the known one. An earlier try may have done it without a word of it.
func (t *trying) changes(ctx context.Context, change []RecipeStep, steps []shelf.Request) error {
	if len(change) == 0 {
		return nil
	}
	g, err := t.guest(t.own.password)
	if err != nil {
		return err
	}
	defer g.leave()
	g.words["old"] = t.known.Password
	for i, q := range change {
		if err = t.step(ctx, g, PartChange, i+1, q.request(), t.own.password); err != nil {
			break
		}
	}
	if err == nil {
		return nil
	}
	in, no := t.goes(ctx, PartSteps, steps, t.own.password)
	if no != nil {
		return err
	}
	in.leave()
	return nil
}

func (t *trying) wrong(ctx context.Context, steps []shelf.Request) error {
	return t.wrongAs(ctx, steps, rand.Text())
}

// wrongAs is an error when a password that is wrong gets in.
func (t *trying) wrongAs(ctx context.Context, steps []shelf.Request, password string) error {
	g, err := t.goes(ctx, PartSteps, steps, password)
	if err == nil {
		g.leave()
		return &triedErr{RecipeTried{Code: TriedProves}}
	}
	if x, ok := triedOf(err); !ok || x.Code == TriedSilent || x.Code == TriedTells {
		return err
	}
	return nil
}

func (t *trying) guest(password string) (*guest, error) {
	words := t.m.words(t.app, Visit{Session: "setup", Address: t.address}, t.own.login, password)
	return t.m.guest(t.app, t.web, t.address, t.r.InnerHost, words, visitor{})
}

func (t *trying) goes(ctx context.Context, part RecipePart, steps []shelf.Request, password string) (*guest, error) {
	g, err := t.guest(password)
	if err != nil {
		return nil, err
	}
	for i, q := range steps {
		if err := t.step(ctx, g, part, i+1, q, password); err != nil {
			g.leave()
			return nil, err
		}
	}
	return g, nil
}

// step looks for the password in the answer before anything else is asked about it.
func (t *trying) step(ctx context.Context, g *guest, part RecipePart, n int, q shelf.Request, password string) error {
	no := func(code RecipeCode, status int, missing string) error {
		return &triedErr{RecipeTried{Code: code, Part: part, Step: n, Status: status, Missing: missing}}
	}
	a, err := g.ask(ctx, q)
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	case errors.Is(err, errSilent):
		return no(TriedSilent, 0, "")
	case err != nil:
		return err
	case t.hide.Holds(a.body) || password == t.own.password && strings.Contains(a.body, password):
		return no(TriedTells, a.status, "")
	case a.status != q.Status && q.Holds("password") && refuses(a.status):
		return no(TriedRefused, a.status, "")
	case a.status != q.Status:
		return no(TriedStatus, a.status, "")
	}
	missing := q.Lacks(a.body, g.words)
	if q.Takes(a.status, a.body, g.words) != nil {
		return no(TriedMissing, a.status, missing)
	}
	return nil
}

var (
	isPage = regexp.MustCompile(`(?i)<(!doctype html|html|head|body)[\s>]`)
	// breaksOut is a script that leaves a frame. One in a file of its own is not seen, so a page without it is only likely to work.
	breaksOut = regexp.MustCompile(`(?i)(\btop\.location|\bparent\.location|\b(window\.)?(top|parent)\s*!==?\s*(window\.)?self\b|\b(window\.)?self\s*!==?\s*(window\.)?(top|parent)\b|<base[^>]+target\s*=\s*["']?_(top|parent))`)
)

// frame looks at the page the owner would see. A page that sends to its login again did not take the session.
func (t *trying) frame(ctx context.Context, g *guest) FactState {
	p, err := t.follow(ctx, g, t.web.Path)
	switch {
	case err != nil:
		return FactUnknown
	case p.status != http.StatusOK || !isPage.MatchString(p.body) || breaksOut.MatchString(p.body):
		return FactFails
	}
	return FactLikely
}

type pageAt struct {
	answered
	path string
}

// follow reads a page of the app through its redirects, as far as they stay at the app.
func (t *trying) follow(ctx context.Context, g *guest, path string) (pageAt, error) {
	if path == "" {
		path = "/"
	}
	for range maxLeads {
		a, err := g.ask(ctx, shelf.Request{Method: http.MethodGet, Path: path, Status: http.StatusOK})
		if err != nil {
			return pageAt{}, err
		}
		if a.status < 300 || a.status > 399 || a.heads.Get("Location") == "" {
			return pageAt{a, path}, nil
		}
		next, ok := t.inside(g, path, a.heads.Get("Location"))
		if !ok {
			return pageAt{}, ErrNoPage
		}
		path = next
	}
	return pageAt{}, ErrNoPage
}

// inside is an address of a page of the app as a path of it.
func (t *trying) inside(g *guest, page, to string) (string, bool) {
	base, err := g.at.Parse(page)
	if err != nil {
		return "", false
	}
	u, err := base.Parse(strings.TrimSpace(to))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() != g.at.Hostname() && u.Host != g.inner && u.Host != g.web.Host {
		return "", false
	}
	u.Fragment = ""
	path := u.RequestURI()
	return path, pathOK(path, nil)
}
