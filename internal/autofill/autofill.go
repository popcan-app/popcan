// Package autofill is the server half of the device autofill protocol: when a device reports a focused fillable field it
// matches the Stash entries bound to that app or site and offers their labels, and when the user picks one it answers
// with the secret to fill. No secret or field text is ever logged; the picked value leaves only in the single respond
// call to the device.
package autofill

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/vault"
)

const (
	// Feature is the device feature that turns the autofill protocol on.
	Feature = "autofill"

	// ttl bounds a pending request, under the device's 120 s before it cancels on its own.
	ttl        = 115 * time.Second
	resubEvery = 5 * time.Second

	maxPending = 32
	maxOffer   = 16
	maxRecent  = 256
	maxGiven   = 64
	tellEvery  = time.Hour

	errNotAllowed = "not_allowed"
)

// Fleet is the device connection the engine listens and answers over.
type Fleet interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error)
}

// Stash matches entries and resolves the picked one. It never hands the engine a sealed secret: AutofillRecords carries
// no value, and AutofillReveal returns only the value to fill.
type Stash interface {
	AutofillRecords(ctx context.Context) ([]vault.AutofillRecord, error)
	AutofillReveal(ctx context.Context, entryID string, want vault.AutofillWant, at vault.Place, by []vault.StashActor) (vault.AutofillSecret, error)
	AutofillBindCert(ctx context.Context, entryID, target, cert string) error
	AutofillDone(ctx context.Context, notes []int64, filled bool) error
	AutofillHolds(ctx context.Context, ids []string, password string) string
	AutofillSave(ctx context.Context, in vault.AutofillTyped, by vault.StashActor) (string, error)
}

// Machine is the rule for a phone on a machine that gets no more trust than it needs. On the machine Popcan runs on it says
// yes to everything.
type Machine interface {
	// Open answers the name of the machine, which is empty for the one Popcan runs on, and whether logins go there at all.
	Open(ctx context.Context) (name string, ok bool)
	// May answers no the first time and asks the owner. target is the package of the app or the site the login is bound to.
	May(ctx context.Context, entry, target string) bool
	// Sent hears of a login right before it goes to the phone, Filled when the phone said that it is filled in.
	Sent(ctx context.Context, entry, target string)
	Filled(ctx context.Context, entry, target string)
}

type here struct{}

func (here) Open(context.Context) (string, bool)      { return "", true }
func (here) May(context.Context, string, string) bool { return true }
func (here) Sent(context.Context, string, string)     {}
func (here) Filled(context.Context, string, string)   {}

type Options struct {
	Stash Stash
	Fleet Fleet
	Log   *slog.Logger
	Now   func() time.Time
	TTL   time.Duration
	Resub time.Duration
	// Driving is everyone but the owner who may have a hand on an app right now.
	Driving func(ctx context.Context, pkg string, user int) []vault.StashActor
	// Hide hears of a value right before it goes to the phone, so that it can be kept from agents.
	Hide func(vault.AutofillSecret)
	// Machine is asked before a login leaves. Without one the phone is on the machine Popcan runs on.
	Machine Machine
	// Unfilled tells the owner that a login they picked was not filled in. It is called at most once an hour for a login and app.
	Unfilled func(ctx context.Context, label, reason string)
	// Asks puts a question to the owner in the panel. Without it only a login that needs no question is saved.
	Asks Asks
	// AppName and Profile name an app and an Android profile.
	AppName func(ctx context.Context, target string) string
	Profile func(ctx context.Context, user int) string
	// Window is how long one login may take to be saved.
	Window time.Duration
}

// pending holds the result of one query, keyed by requestId: the entries offered and, for each, the app binding to
// remember on the first confirmed fill. It never holds a secret value.
type pending struct {
	expires time.Time
	entries map[string]candidate
	pkg     string
	user    int
	by      []vault.StashActor
	want    vault.AutofillWant
}

// given is a login that went to the phone and waits for its word. It holds no value.
type given struct {
	expires time.Time
	entry   string
	label   string
	target  string
	notes   []int64
	owner   bool
}

type Engine struct {
	st    Stash
	fl    Fleet
	log   *slog.Logger
	now   func() time.Time
	ttl   time.Duration
	resub time.Duration
	who   func(ctx context.Context, pkg string, user int) []vault.StashActor
	hide  func(vault.AutofillSecret)
	at    Machine
	tell  func(ctx context.Context, label, reason string)

	mu      sync.Mutex
	watched bool
	pend    map[string]*pending
	recent  []string
	given   map[string]given
	told    map[string]time.Time

	asks    Asks
	appName func(ctx context.Context, target string) string
	profile func(ctx context.Context, user int) string
	window  time.Duration
	saving  map[string]context.CancelFunc
}

func New(o Options) *Engine {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.TTL <= 0 {
		o.TTL = ttl
	}
	if o.Resub <= 0 {
		o.Resub = resubEvery
	}
	if o.Driving == nil {
		o.Driving = func(context.Context, string, int) []vault.StashActor { return nil }
	}
	if o.Hide == nil {
		o.Hide = func(vault.AutofillSecret) {}
	}
	if o.Machine == nil {
		o.Machine = here{}
	}
	if o.Unfilled == nil {
		o.Unfilled = func(context.Context, string, string) {}
	}
	if o.AppName == nil {
		o.AppName = func(_ context.Context, target string) string { return target }
	}
	if o.Profile == nil {
		o.Profile = func(_ context.Context, user int) string { return "the Android profile " + strconv.Itoa(user) }
	}
	if o.Window <= 0 {
		o.Window = saveWindow
	}
	return &Engine{asks: o.Asks, appName: o.AppName, profile: o.Profile, window: o.Window, saving: map[string]context.CancelFunc{}, tell: o.Unfilled, given: map[string]given{}, told: map[string]time.Time{}, at: o.Machine, who: o.Driving, hide: o.Hide, st: o.Stash, fl: o.Fleet, log: o.Log, now: o.Now, ttl: o.TTL, resub: o.Resub, pend: map[string]*pending{}}
}

func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(e.resub)
	defer t.Stop()
	for {
		e.watch(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (e *Engine) watch(ctx context.Context) {
	e.mu.Lock()
	if e.watched {
		e.mu.Unlock()
		return
	}
	ch, stop, err := e.fl.Subscribe(ctx)
	if err != nil {
		e.mu.Unlock()
		return
	}
	e.watched = true
	e.mu.Unlock()
	go e.listen(ctx, ch, stop)
}

func (e *Engine) unwatch() {
	e.mu.Lock()
	e.watched = false
	e.mu.Unlock()
}

func (e *Engine) listen(ctx context.Context, ch <-chan deviceapi.Event, stop func()) {
	defer e.unwatch()
	defer stop()
	defer func() { _ = recover() }()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			e.dispatch(ctx, ev)
		}
	}
}

func (e *Engine) dispatch(ctx context.Context, ev deviceapi.Event) {
	switch ev.Name {
	case fleet.EventReconnected:
		e.forgetAll()
	case deviceapi.EventAutofillQuery:
		if q, err := deviceapi.DecodeAutofillQuery(ev.Data); err == nil {
			e.handleQuery(ctx, q)
		}
	case deviceapi.EventAutofillGet:
		if g, err := deviceapi.DecodeAutofillGet(ev.Data); err == nil {
			e.handleGet(ctx, g)
		}
	case deviceapi.EventAutofillDone:
		if d, err := deviceapi.DecodeAutofillDone(ev.Data); err == nil {
			e.handleDone(ctx, d)
		}
	case deviceapi.EventAutofillSave:
		if s, err := deviceapi.DecodeAutofillSave(ev.Data); err == nil {
			e.beginSave(ctx, s)
		}
	case deviceapi.EventAutofillCancel:
		if r, err := deviceapi.DecodeRequestRef(ev.Data); err == nil {
			e.cancelSave(r.RequestID)
			e.drop(r.RequestID)
		}
	}
}

func (e *Engine) handleQuery(ctx context.Context, q deviceapi.AutofillQuery) {
	if !e.begin(q.RequestID) {
		return
	}
	recs, err := e.st.AutofillRecords(ctx)
	if err != nil {
		e.log.Debug("autofill records failed")
		e.forget(q.RequestID)
		return
	}
	who := parseQuery(q.Package, q.User, q.Signers, q.WebDomain)
	cands := match(who, recs)
	by := e.who(ctx, q.Package, q.User)
	p := &pending{expires: e.now().Add(e.ttl), entries: make(map[string]candidate, len(cands)), pkg: q.Package, user: q.User, by: by, want: wanted(q.Fields)}
	_, there := e.at.Open(ctx)
	if !there {
		cands = nil
	}
	offer := deviceapi.AutofillOffer{RequestID: q.RequestID, Entries: []deviceapi.AutofillEntry{}, Save: there && len(by) == 0 && who.keeps(q.WebDomain)}
	for _, c := range cands {
		if len(offer.Entries) == maxOffer {
			break
		}
		if !open(c, by) {
			continue
		}
		p.entries[c.rec.ID] = c
		offer.Entries = append(offer.Entries, deviceapi.AutofillEntry{ID: c.rec.ID, Label: c.rec.Label, Username: c.rec.Username})
	}
	e.mu.Lock()
	e.pend[q.RequestID] = p
	e.mu.Unlock()
	if err := e.fl.Do(ctx, func(c *deviceapi.Client) error { return c.AutofillOffer(ctx, offer) }); err != nil {
		e.log.Debug("autofill offer failed", "code", deviceapi.Code(err))
	}
}

func (e *Engine) handleGet(ctx context.Context, g deviceapi.AutofillGet) {
	e.mu.Lock()
	p := e.pend[g.RequestID]
	if p != nil && !p.expires.After(e.now()) {
		p = nil
	}
	var c candidate
	ok := false
	if p != nil {
		c, ok = p.entries[g.EntryID]
	}
	e.mu.Unlock()
	defer e.forget(g.RequestID)
	if p == nil {
		return
	}
	if !ok {
		e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Error: errNotAllowed})
		return
	}
	by := slices.Clone(p.by)
	for _, a := range e.who(ctx, p.pkg, p.user) {
		if !slices.Contains(by, a) {
			by = append(by, a)
		}
	}
	if !open(c, by) {
		e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Error: errNotAllowed})
		return
	}
	name, ok := e.at.Open(ctx)
	if !ok || !e.at.May(ctx, g.EntryID, c.target) {
		e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Error: errNotAllowed})
		return
	}
	owner := len(by) == 0
	if owner {
		by = []vault.StashActor{{Kind: "you", Name: name}}
	}
	sec, err := e.st.AutofillReveal(ctx, g.EntryID, p.want, vault.Place{App: deviceapi.FormatAppTarget(p.pkg, p.user)}, by)
	if err != nil {
		e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Error: errNotAllowed})
		return
	}
	if len(sec.Notes) > 0 && c.bindTarget != "" && c.bindCert != "" {
		if err := e.st.AutofillBindCert(ctx, g.EntryID, c.bindTarget, c.bindCert); err != nil {
			e.log.Debug("autofill bind cert failed")
		}
	}
	e.hide(sec)
	if sec.Password != "" || sec.OTP != "" {
		e.at.Sent(ctx, g.EntryID, c.target)
	}
	e.give(g.RequestID, given{entry: g.EntryID, label: c.rec.Label, target: c.target, notes: sec.Notes, owner: owner})
	e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Username: sec.Username, Password: sec.Password, OTP: sec.OTP})
}

func (e *Engine) give(requestID string, g given) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	for id, old := range e.given {
		if !old.expires.After(now) {
			delete(e.given, id)
		}
	}
	if len(e.given) < maxGiven {
		g.expires = now.Add(e.ttl)
		e.given[requestID] = g
	}
}

// handleDone notes what became of a login that went out. Without the phone's word it stays noted as sent, never as filled in.
func (e *Engine) handleDone(ctx context.Context, d deviceapi.AutofillDone) {
	now := e.now()
	e.mu.Lock()
	g, ok := e.given[d.RequestID]
	ok = ok && g.entry == d.EntryID && g.expires.After(now)
	tell := false
	if ok {
		delete(e.given, d.RequestID)
		tell = !d.Filled && g.owner && d.Reason != deviceapi.AutofillGone && e.untold(g.entry+" "+g.target, now)
	}
	e.mu.Unlock()
	if !ok {
		return
	}
	if err := e.st.AutofillDone(ctx, g.notes, d.Filled); err != nil {
		e.log.Warn("what became of a login on the phone is not noted", "error", err)
	}
	if d.Filled {
		e.at.Filled(ctx, g.entry, g.target)
	}
	if tell {
		e.tell(ctx, g.label, d.Reason)
	}
}

func (e *Engine) untold(key string, now time.Time) bool {
	for k, at := range e.told {
		if now.Sub(at) >= tellEvery {
			delete(e.told, k)
		}
	}
	if _, ok := e.told[key]; ok {
		return false
	}
	e.told[key] = now
	return true
}

// wanted reads from an app's fields what its form takes. The hint is what the phone took a field for: one it means to leave
// alone, such as a password field that is not shown, has none.
func wanted(fields []deviceapi.AutofillField) vault.AutofillWant {
	var w vault.AutofillWant
	for _, f := range fields {
		s := strings.ToLower(f.Hint)
		switch {
		case strings.Contains(s, "otp") || strings.Contains(s, "one-time-code"):
			w.Code = true
		case strings.Contains(s, "new-password") || strings.Contains(s, "newpassword"):
		case strings.Contains(s, "password"):
			w.Password = true
		case strings.Contains(s, "username") || strings.Contains(s, "email"):
			w.Login = true
		}
	}
	return w
}

// open says whether an entry may be offered and filled while these use the phone. An app seen for the first time needs the
// owner's own tap: its certificate is trusted from then on.
func open(c candidate, by []vault.StashActor) bool {
	return len(by) == 0 || c.bindTarget == "" && vault.Open(c.rec.Access, c.rec.NoClients, by)
}

func (e *Engine) respond(ctx context.Context, r deviceapi.AutofillResponse) {
	err := e.fl.Do(ctx, func(c *deviceapi.Client) error {
		_, err := c.AutofillRespond(ctx, r)
		return err
	})
	if err != nil {
		e.log.Debug("autofill respond failed", "code", deviceapi.Code(err))
	}
}

// begin claims a requestId for a new query. A requestId already pending or lately answered is refused (replay defence),
// and the number of live requests is bounded (MOD-13). Expired requests are swept first.
func (e *Engine) begin(requestID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sweep()
	if _, ok := e.pend[requestID]; ok || slices.Contains(e.recent, requestID) {
		return false
	}
	if len(e.pend) >= maxPending {
		return false
	}
	e.pend[requestID] = &pending{expires: e.now().Add(e.ttl)}
	return true
}

func (e *Engine) sweep() {
	now := e.now()
	for id, p := range e.pend {
		if !p.expires.After(now) {
			delete(e.pend, id)
		}
	}
}

func (e *Engine) forget(requestID string) {
	e.mu.Lock()
	delete(e.pend, requestID)
	if !slices.Contains(e.recent, requestID) {
		e.recent = append(e.recent, requestID)
		if len(e.recent) > maxRecent {
			e.recent = e.recent[len(e.recent)-maxRecent:]
		}
	}
	e.mu.Unlock()
}

func (e *Engine) drop(requestID string) {
	e.mu.Lock()
	delete(e.pend, requestID)
	e.mu.Unlock()
}

func (e *Engine) forgetAll() {
	e.mu.Lock()
	clear(e.pend)
	e.mu.Unlock()
}
