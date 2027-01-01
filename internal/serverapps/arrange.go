package serverapps

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Codes of a sign-in that fails, beside CodeOneWho.
const (
	CodeOneRefused = string(SignInRefused)
	CodeOneSilent  = string(SignInSilent)
	// CodeOneAsks: the app does not ask Popcan where it was told to.
	CodeOneAsks = "asks"
)

const (
	// arrangeFor is how long one step of the job may take.
	arrangeFor = 10 * time.Minute
	// begunAt stands before the address in the row of an app whose sign-in is being set up. Until that is done the app may be
	// in any state, and what it says of itself is not what the owner chose.
	begunAt = "begun "
	// begunAnew is the same after the owner chose to set it up again.
	begunAnew = begunAt + "anew "
)

var (
	errArranged = errors.New("serverapps: not all of the app could be set up")
	errNoRecipe = errors.New("serverapps: how to sign in to the app is not known now")
)

// arrangement is the arranger over the tables of the sign-in and the settings.
type arrangement struct{ m *Manager }

var _ arranger = arrangement{}

func newArranger(m *Manager) arranger { return arrangement{m} }

func (a arrangement) part() part { return part{perform: a.perform} }

// arranging is one step of the job for one app.
type arranging struct {
	m   *Manager
	w   *work
	r   record
	t   shelf.Test
	p   spec.Plan
	row db.ServerAppSignIn
	// outer ends only with the server.
	outer context.Context
}

func (a arrangement) perform(outer context.Context, w *work) error {
	if a.m.o.Dial == nil {
		return ErrNotBuilt
	}
	r, t, err := a.m.enters(outer, w.app)
	if err != nil {
		return err
	}
	x := &arranging{m: a.m, w: w, r: r, t: t, p: r.runs.plan, outer: outer}
	if err := x.read(outer); err != nil {
		return err
	}
	if !x.p.SetsUp() {
		return x.shut(outer)
	}
	ctx, done := context.WithTimeout(outer, arrangeFor)
	defer done()
	switch {
	case w.triesWays() && w.step == StepSettings:
		return x.sends(ctx)
	case w.triesWays():
		return nil
	case x.p.First == spec.FirstNone && w.step == StepSignIn:
		return x.shut(ctx)
	case x.p.First == spec.FirstNone && w.step != StepSettings:
		return nil
	case x.p.First == spec.FirstNone:
		return x.settings(ctx)
	case w.step == StepAccount:
		return x.account(ctx)
	case OneSignInState(x.row.State) == OneSignInWaits && x.row.Code == CodeOneAccount:
		return nil
	case x.t.Enter == nil:
		return errNoRecipe
	case w.step == StepSignIn:
		return x.signIn(ctx)
	case w.step == StepPeople:
		return x.people(ctx)
	case w.step == StepSettings:
		return x.settings(ctx)
	}
	return ErrInvalid
}

func (x *arranging) read(ctx context.Context) error {
	row, err := some(x.m.o.Store.Q.ServerAppSignInGet(ctx, x.w.app))
	if err == nil && row != nil {
		x.row = *row
	}
	return err
}

func (x *arranging) now() int64 { return x.m.o.Now().Unix() }

func (x *arranging) say(state OneSignInState, code string, step Step) error {
	defer x.m.ring()
	x.row.State, x.row.Code, x.row.Step = string(state), code, string(step)
	return x.m.o.Store.Q.ServerAppSignInState(x.outer, db.ServerAppSignInStateParams{App: x.w.app, State: string(state), Code: code, Step: string(step), Now: x.now()})
}

// shut lets nobody but the arrangement in by Popcan.
func (x *arranging) shut(ctx context.Context) error {
	if _, err := x.m.o.Store.Q.ServerAppSignInClose(ctx, x.w.app); err != nil {
		return err
	}
	if x.m.o.OneSignIn != nil {
		x.m.o.OneSignIn.End(x.w.app)
	}
	return nil
}

// fails writes down why the sign-in does not work. The settings are made all the same, so the job goes on.
func (x *arranging) fails(step Step, why error) error {
	if x.outer.Err() != nil {
		return x.outer.Err()
	}
	x.m.warn(x.outer, "the sign-in of an app with Popcan was not set up", x.w.app, why)
	if err := x.say(OneSignInFails, codeOfSignIn(why), step); err != nil {
		return err
	}
	_, err := x.m.o.Store.Q.ServerAppSignInTried(x.outer, x.w.app)
	return err
}

func codeOfSignIn(err error) string {
	switch {
	case errors.Is(err, errWho):
		return CodeOneWho
	case errors.Is(err, errAsks), errors.Is(err, oidc.ErrBack), errors.Is(err, oidc.ErrAsk):
		return CodeOneAsks
	case errors.Is(err, errSilent), errors.Is(err, context.DeadlineExceeded):
		return CodeOneSilent
	}
	return CodeOneRefused
}

func (m *Manager) opensForOthers(ctx context.Context, app string) (bool, error) {
	all, err := m.o.Store.Q.PersonAppsAll(ctx)
	return slices.ContainsFunc(all, func(r db.PersonAppsAllRow) bool { return r.App == app }), err
}

// account finds the login of the owner. It makes an account only right after the first installation, when Old of the job is
// empty, or where it had begun to: in an app that is used already somebody may have made theirs by hand.
func (x *arranging) account(ctx context.Context) error {
	if x.t.Enter == nil {
		return x.say(OneSignInWaits, CodeOneAccount, "")
	}
	address, err := x.m.addressOf(ctx, x.w.app)
	if err != nil {
		return err
	}
	for until := x.m.o.Now().Add(signInFor); ; {
		err = x.claimed(ctx, address)
		if !errors.Is(err, errSilent) || !x.m.o.Now().Before(until) {
			break
		}
		if err := x.m.wait(ctx, signInEvery); err != nil {
			return err
		}
	}
	switch {
	case x.outer.Err() != nil:
		return x.outer.Err()
	case errors.Is(err, ErrNoSignIn), errors.Is(err, errRefused):
		return x.say(OneSignInWaits, CodeOneAccount, "")
	case err != nil:
		return errors.Join(errArranged, x.fails(StepAccount, err))
	}
	if err := x.m.at(x.outer, x.w.step, "during"); err != nil {
		return err
	}
	if s := OneSignInState(x.row.State); s == OneSignInWaits || s == OneSignInFails {
		return x.say("", "", "")
	}
	return nil
}

func (x *arranging) claimed(ctx context.Context, address string) error {
	if _, _, err := x.m.login(ctx, x.w.app, x.p, ""); errors.Is(err, ErrNoSignIn) {
		have, _, err := x.m.values(ctx, x.w.app)
		if err != nil {
			return err
		}
		if x.w.d.Old != "" && have[ownersSecret] == "" {
			return ErrNoSignIn
		}
		if _, _, err := x.m.claim(ctx, x.w.app, x.r, x.t, Visit{Address: address}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	s, err := x.owner(ctx, address)
	if err == nil {
		s.leave()
	}
	return err
}

// owner is a new session of the owner by the recipe, which knows the words of Popcan too.
func (x *arranging) owner(ctx context.Context, address string) (*session, error) {
	login, password, err := x.m.login(ctx, x.w.app, x.p, "")
	if err != nil {
		return nil, err
	}
	secrets, err := x.secrets(ctx)
	if err != nil {
		return nil, err
	}
	more := map[string]string{"tz": zoneOr(x.m.o.Zone(ctx))}
	if x.m.o.OneSignIn != nil {
		more = x.m.popcanWords(ctx, x.w.app, address, x.row.Address, oidc.Who{})
		_, more["secret"] = x.m.o.OneSignIn.Client(x.w.app)
	}
	maps.Copy(more, secrets)
	s, err := x.m.byRecipe(ctx, x.r, x.t, Visit{Address: address}, login, password, more)
	if err == nil {
		s.given = slices.Collect(maps.Keys(secrets))
	}
	return s, err
}

// secrets are the values the steps of the file send.
func (x *arranging) secrets(ctx context.Context) (map[string]string, error) {
	out, names := map[string]string{}, x.p.SecretWords()
	if len(names) == 0 {
		return out, nil
	}
	have, _, err := x.m.values(ctx, x.w.app)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		value, ok := have[name]
		if !ok {
			return nil, ErrValue
		}
		out[name] = value
	}
	return out, nil
}

// sessions are those the settings ask in: one of the owner, or one for each page of an app without accounts.
type sessions struct {
	x             *arranging
	address, last string
	secrets       map[string]string
	at            map[string]*session
}

func (x *arranging) sessions(ctx context.Context, address string) (*sessions, error) {
	all := &sessions{x: x, address: address, last: x.row.Address, at: map[string]*session{}}
	if x.p.First != spec.FirstNone {
		s, err := x.owner(ctx, address)
		if err != nil {
			return nil, err
		}
		all.at[""] = s
		return all, nil
	}
	secrets, err := x.secrets(ctx)
	if err != nil {
		return nil, err
	}
	all.secrets = secrets
	for _, service := range append([]string{""}, pageNames(x.p)...) {
		if err := all.answers(ctx, service); err != nil {
			all.leave()
			return nil, err
		}
	}
	return all, nil
}

func pageNames(p spec.Plan) []string {
	out := []string{}
	for _, x := range p.Pages {
		out = append(out, x.Service)
	}
	return out
}

// answers waits until a page answers anything: a program that is still starting takes no setting.
func (a *sessions) answers(ctx context.Context, service string) error {
	m, page, own := a.x.m, pageOf(a.x.p, service), a.address
	if service != "" {
		own = m.o.Address(ctx, spec.PageKey(a.x.w.app, service))
	}
	s, err := m.asNobody(ctx, a.x.r, page, own, a.address, a.last, a.secrets)
	if err != nil {
		return err
	}
	a.at[service] = s
	for until := m.o.Now().Add(signInFor); ; {
		_, err := s.ask(ctx, shelf.Request{Method: http.MethodGet, Path: cmp.Or(page.Path, "/"), Status: http.StatusOK})
		if err == nil || !m.o.Now().Before(until) {
			return err
		}
		if err := m.wait(ctx, signInEvery); err != nil {
			return err
		}
	}
}

func (a *sessions) of(s spec.Setting) *session { return a.page(s.At) }

func (a *sessions) page(service string) *session {
	if a == nil {
		return nil
	}
	if at, ok := a.at[service]; ok {
		return at
	}
	return a.at[""]
}

func (a *sessions) leave() {
	if a == nil {
		return
	}
	for _, s := range a.at {
		s.leave()
	}
}

func (x *arranging) signIn(ctx context.Context) error {
	s := x.p.OneSignIn
	switch {
	case s == nil:
		return x.shut(ctx)
	case x.m.o.OneSignIn == nil:
		return nil
	case s.Way == spec.WayAccounts:
		return x.accounts(ctx)
	case OneSignInState(x.row.State) == OneSignInOwn:
		return nil
	case x.r.Machine != "":
		return x.handsOff(ctx, OneSignInElsewhere)
	case x.p.SignInTaken():
		return x.handsOff(ctx, OneSignInOwn)
	}
	address, err := x.m.addressOf(ctx, x.w.app)
	if err != nil {
		return err
	}
	if address == "" {
		return x.say(OneSignInWaits, CodeOneAddress, "")
	}
	if done, err := x.onlySettings(ctx, address); err != nil || done {
		return err
	}
	o, err := x.owner(ctx, address)
	if err != nil {
		return x.fails(StepSignIn, err)
	}
	defer o.leave()
	first, begun := x.row.OnAt == 0, strings.HasPrefix(x.row.Done, begunAt)
	if theirs, err := x.theirs(ctx, o, first, begun); err != nil {
		return x.fails(StepSignIn, err)
	} else if theirs {
		return x.handsOff(ctx, OneSignInOwn)
	}
	if err := x.begins(ctx, address); err != nil {
		return err
	}
	if err := x.m.at(x.outer, x.w.step, "during"); err != nil {
		return err
	}
	steps := s.Renew
	if first {
		steps = s.Enable
	}
	if err := o.run(ctx, steps); err != nil {
		return x.fails(StepSignIn, err)
	}
	if err := o.run(ctx, s.Link); err != nil {
		return x.fails(StepSignIn, err)
	}
	if err := x.same(ctx, o, address, oidc.Who{}); err != nil {
		return x.fails(StepSignIn, err)
	}
	return nil
}

func (x *arranging) handsOff(ctx context.Context, state OneSignInState) error {
	if err := x.shut(ctx); err != nil {
		return err
	}
	return x.say(state, "", "")
}

// theirs says that the owner set up another sign-in, or switched off the one of Popcan. After an arrangement that was cut
// short a sign-in that is off is Popcan's own doing. One that is filled in but off gives way only to "Set up again".
func (x *arranging) theirs(ctx context.Context, o *session, first, begun bool) (bool, error) {
	switch s := x.p.OneSignIn; {
	case first:
		for _, q := range []*spec.Step{s.Own, s.Filled} {
			if q == nil || q == s.Filled && x.anew() {
				continue
			}
			if is, err := o.asks(ctx, *q); err != nil || is {
				return is, err
			}
		}
	case !first && !begun && s.Still != nil:
		on, err := o.asks(ctx, *s.Still)
		return err == nil && !on, err
	}
	return false, nil
}

func (x *arranging) anew() bool {
	return x.row.BegunAt < 0 || strings.HasPrefix(x.row.Done, begunAnew)
}

// onlySettings says that the sign-in is as it should be and the job is here for a setting that failed.
func (x *arranging) onlySettings(ctx context.Context, address string) (bool, error) {
	sum := sumOfSignIn(x.p)
	if OneSignInState(x.row.State) != OneSignInOn || x.row.Open == 0 || x.row.Done != sum || x.row.Address != address {
		return false, nil
	}
	all, err := x.m.o.Store.Q.ServerAppSettingsOf(ctx, x.w.app)
	if err != nil || slices.ContainsFunc(all, failedSetting(x.p)) {
		return err == nil, err
	}
	return x.m.waysTroubled(ctx, x.w.app, x.p, x.r.Machine)
}

func (x *arranging) begins(ctx context.Context, address string) error {
	begun := begunAt
	if x.anew() {
		begun = begunAnew
	}
	err := x.m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := q.ServerAppSignInShut(ctx, db.ServerAppSignInShutParams{App: x.w.app, Now: x.now(), Form: x.p.OneSignIn.Form}); err != nil {
			return err
		}
		if _, err := q.ServerAppSignInDone(ctx, db.ServerAppSignInDoneParams{App: x.w.app, Done: begun + address}); err != nil {
			return err
		}
		return q.ServerAppSignInState(ctx, db.ServerAppSignInStateParams{App: x.w.app, Now: x.now()})
	})
	if err != nil {
		return err
	}
	x.m.o.OneSignIn.End(x.w.app)
	x.m.ring()
	return x.read(ctx)
}

// same goes through the sign-in with Popcan and holds whom the app sees then against whom it sees by the password.
func (x *arranging) same(ctx context.Context, by *session, address string, w oidc.Who) error {
	want, err := by.who(ctx, *x.p.OneSignIn.Who)
	if err != nil {
		return err
	}
	s, err := x.m.round(ctx, x.r, address, x.row.Address, w, oidc.Arrangement, visitor{})
	if err != nil {
		return err
	}
	defer s.leave()
	got, err := s.who(ctx, *x.p.OneSignIn.Who)
	if err == nil && got != want {
		err = errWho
	}
	return err
}

// people joins the accounts Popcan knows, the first time alone, and then opens the door for everybody.
func (x *arranging) people(ctx context.Context) error {
	address, begun := strings.CutPrefix(strings.Replace(x.row.Done, begunAnew, begunAt, 1), begunAt)
	if x.p.OneSignIn == nil || x.m.o.OneSignIn == nil || !begun || x.row.State != "" || x.r.Machine != "" {
		return nil
	}
	if x.row.OnAt == 0 {
		if err := x.join(ctx, address); err != nil {
			return err
		}
		if after := x.p.OneSignIn.After; len(after) > 0 {
			o, err := x.owner(ctx, address)
			if err == nil {
				err = o.run(ctx, after)
				o.leave()
			}
			if err != nil {
				return x.fails(StepPeople, err)
			}
		}
	}
	if err := x.m.at(x.outer, x.w.step, "during"); err != nil {
		return err
	}
	defer x.m.ring()
	return x.m.o.Store.Tx(x.outer, func(q *db.Queries) error {
		if _, err := q.ServerAppSignInOpen(x.outer, db.ServerAppSignInOpenParams{App: x.w.app, Address: address, Now: x.now()}); err != nil {
			return err
		}
		_, err := q.ServerAppSignInDone(x.outer, db.ServerAppSignInDoneParams{App: x.w.app, Done: sumOfSignIn(x.p)})
		return err
	})
}

// join leaves out whoever cannot be joined: they go on with their password, and Popcan names them.
func (x *arranging) join(ctx context.Context, address string) error {
	all, err := x.m.o.Store.Q.PersonLoginsOfApp(ctx, x.w.app)
	if err != nil {
		return err
	}
	for _, l := range all {
		err := x.joins(ctx, address, l)
		if x.outer.Err() != nil {
			return x.outer.Err()
		}
		good := x.now()
		if err != nil {
			good = 0
			x.m.warn(ctx, "the account of somebody in an app was not joined", x.w.app, err)
		}
		if _, err := x.m.o.Store.Q.PersonLoginJoined(x.outer, db.PersonLoginJoinedParams{Now: good, Person: l.Person, App: x.w.app, Login: l.Login}); err != nil {
			return err
		}
	}
	return nil
}

// links joins the account of somebody in the session of the owner, for an app that does not do it at the first sign-in.
func (x *arranging) links(ctx context.Context, address string, l db.PeopleLogin) error {
	if len(x.p.OneSignIn.Link) == 0 {
		return nil
	}
	o, err := x.owner(ctx, address)
	if err != nil {
		return err
	}
	defer o.leave()
	o.words = x.wordsOf(ctx, o.words, address, l)
	return o.run(ctx, x.p.OneSignIn.Link)
}

func (x *arranging) joins(ctx context.Context, address string, l db.PeopleLogin) error {
	password, err := x.m.o.Secrets.Value(ctx, l.Secret, reader)
	if err != nil {
		return err
	}
	w := oidc.Who{Person: l.Person}
	s, err := x.m.byRecipe(ctx, x.r, x.t, Visit{Person: l.Person, Address: address}, l.Login, password, x.m.popcanWords(ctx, x.w.app, address, x.row.Address, w))
	if err != nil {
		return err
	}
	defer s.leave()
	// Only now: whoever is linked to an account gets into it without a password from then on.
	if err := x.links(ctx, address, l); err != nil {
		return err
	}
	return x.same(ctx, s, address, w)
}

func failedSetting(p spec.Plan) func(db.ServerAppSetting) bool {
	return func(r db.ServerAppSetting) bool {
		return ServerAppSettingState(r.State) == SettingFailed && slices.ContainsFunc(p.Settings, func(s spec.Setting) bool { return s.Name == r.Name })
	}
}

// settings makes what the owner does not have yet, each once in the life of the data.
func (x *arranging) settings(ctx context.Context) error {
	err := x.sets(ctx)
	if x.outer.Err() != nil {
		return x.outer.Err()
	}
	if err := x.sends(ctx); err != nil {
		return err
	}
	if err != nil {
		x.m.warn(x.outer, "a first setting of an app was not made", x.w.app, err)
	}
	q, failed := x.m.o.Store.Q, OneSignInState(x.row.State) == OneSignInFails
	if err != nil && !failed {
		// A row is there from now on, also for an app that has nothing but settings.
		if err := x.say(OneSignInState(x.row.State), x.row.Code, Step(x.row.Step)); err != nil {
			return err
		}
		if _, err := q.ServerAppSignInTried(x.outer, x.w.app); err != nil {
			return err
		}
	}
	if err != nil || failed {
		return errors.Join(errArranged, err)
	}
	if x.row.At == 0 {
		if err := x.say("", "", ""); err != nil {
			return err
		}
	}
	_, err = q.ServerAppSignInDone(x.outer, db.ServerAppSignInDoneParams{App: x.w.app, Done: sumOfSignIn(x.p)})
	return err
}

func (x *arranging) sets(ctx context.Context) error {
	if len(x.p.Settings) == 0 {
		return nil
	}
	address, err := x.m.addressOf(ctx, x.w.app)
	if err != nil {
		return err
	}
	rows, err := x.m.o.Store.Q.ServerAppSettingsOf(ctx, x.w.app)
	if err != nil {
		return err
	}
	is, open := map[string]ServerAppSettingState{}, []spec.Setting{}
	for _, r := range rows {
		is[r.Name] = ServerAppSettingState(r.State)
	}
	for _, s := range x.p.Settings {
		if (address != "" || !namesAddress(s)) && is[s.Name] != SettingDone && is[s.Name] != SettingYours {
			open = append(open, s)
		}
	}
	if len(open) == 0 {
		return nil
	}
	o, err := x.sessions(ctx, address)
	if err != nil {
		return err
	}
	defer o.leave()
	if err := x.looks(ctx, o, open, is); err != nil {
		return err
	}
	if err := x.m.at(x.outer, x.w.step, "during"); err != nil {
		return err
	}
	for _, s := range open {
		if is[s.Name] == SettingYours {
			continue
		}
		if e := x.setUp(ctx, o.of(s), s, is[s.Name]); e != nil {
			if x.outer.Err() != nil {
				return x.outer.Err()
			}
			err = errors.Join(err, e, x.put(x.outer, x.m.o.Store.Q, s.Name, SettingFailed))
		}
	}
	return err
}

// looks asks for all settings nobody asked for yet before the first is made, and keeps the answers together: what Popcan makes
// must not count as something the owner had.
func (x *arranging) looks(ctx context.Context, o *sessions, open []spec.Setting, is map[string]ServerAppSettingState) error {
	found := map[string]ServerAppSettingState{}
	for _, s := range open {
		if is[s.Name] != "" {
			continue
		}
		found[s.Name] = SettingWanted
		if s.There == nil {
			continue
		}
		there, err := o.of(s).asks(ctx, *s.There)
		if err != nil {
			return err
		}
		if there {
			found[s.Name] = SettingYours
		}
	}
	return x.m.o.Store.Tx(x.outer, func(q *db.Queries) error {
		for name, state := range found {
			if err := x.put(x.outer, q, name, state); err != nil {
				return err
			}
			is[name] = state
		}
		return nil
	})
}

func (x *arranging) setUp(ctx context.Context, o *session, s spec.Setting, was ServerAppSettingState) error {
	q := x.m.o.Store.Q
	if was != SettingWanted || s.There == nil {
		done, err := o.asks(ctx, *s.Check)
		if err != nil {
			return err
		}
		if done {
			return x.put(ctx, q, s.Name, SettingDone)
		}
	}
	if err := x.put(ctx, q, s.Name, SettingBegun); err != nil {
		return err
	}
	did := o.run(ctx, s.Do)
	if did != nil && !errors.Is(did, run.ErrLate) && !errors.Is(did, run.ErrUnavailable) {
		return did
	}
	if err := x.m.at(x.outer, x.w.step, "set "+s.Name); err != nil {
		return err
	}
	done, err := o.asks(ctx, *s.Check)
	if err == nil && !done {
		err = errUnlike
	}
	if err != nil {
		return errors.Join(did, err)
	}
	return x.put(ctx, q, s.Name, SettingDone)
}

func (x *arranging) put(ctx context.Context, q *db.Queries, name string, state ServerAppSettingState) error {
	defer x.m.ring()
	return q.ServerAppSettingPut(ctx, db.ServerAppSettingPutParams{App: x.w.app, Name: name, State: string(state), Now: x.now()})
}

func namesAddress[T spec.Setting | spec.Sending](s T) bool {
	b, err := json.Marshal(s)
	return err != nil || strings.Contains(string(b), "{address}")
}

// sumOfSignIn is the text of both blocks as a sum. What was arranged with another one is arranged again.
func sumOfSignIn(p spec.Plan) string {
	b, _ := json.Marshal([]any{p.WithSignIn(false).OneSignIn, p.Settings})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
