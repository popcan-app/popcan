// Package autofill is the server half of the device autofill protocol: when a device reports a focused fillable field it
// matches the Stash entries bound to that app or site and offers their labels, and when the user picks one it answers
// with the secret to fill. No secret or field text is ever logged; the picked value leaves only in the single respond
// call to the device.
package autofill

import (
	"context"
	"log/slog"
	"slices"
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
}

// Machine is the rule for a phone on a machine that gets no more trust than it needs. On the machine Popcan runs on it says
// yes to everything.
type Machine interface {
	// Open answers the name of the machine, which is empty for the one Popcan runs on, and whether logins go there at all.
	Open(ctx context.Context) (name string, ok bool)
	// May answers no the first time and asks the owner. target is the site, or the app when there is none.
	May(ctx context.Context, entry, target string) bool
	Filled(ctx context.Context, entry, target string)
}

type here struct{}

func (here) Open(context.Context) (string, bool)      { return "", true }
func (here) May(context.Context, string, string) bool { return true }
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
	// target is what the owner allows a login for on another machine.
	target string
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

	mu      sync.Mutex
	watched bool
	pend    map[string]*pending
	recent  []string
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
	return &Engine{at: o.Machine, who: o.Driving, hide: o.Hide, st: o.Stash, fl: o.Fleet, log: o.Log, now: o.Now, ttl: o.TTL, resub: o.Resub, pend: map[string]*pending{}}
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
	case deviceapi.EventAutofillCancel:
		if r, err := deviceapi.DecodeRequestRef(ev.Data); err == nil {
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
	cands := match(parseQuery(q.Package, q.User, q.Signers, q.WebDomain), recs)
	by := e.who(ctx, q.Package, q.User)
	p := &pending{expires: e.now().Add(e.ttl), entries: make(map[string]candidate, len(cands)), pkg: q.Package, user: q.User, by: by, want: wanted(q.Fields), target: targetOf(q)}
	if _, ok := e.at.Open(ctx); !ok {
		cands = nil
	}
	offer := deviceapi.AutofillOffer{RequestID: q.RequestID, Entries: []deviceapi.AutofillEntry{}}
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
	if !ok || !e.at.May(ctx, g.EntryID, p.target) {
		e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Error: errNotAllowed})
		return
	}
	if len(by) == 0 {
		by = []vault.StashActor{{Kind: "you", Name: name}}
	}
	sec, err := e.st.AutofillReveal(ctx, g.EntryID, p.want, vault.Place{App: deviceapi.FormatAppTarget(p.pkg, p.user)}, by)
	if err != nil {
		e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Error: errNotAllowed})
		return
	}
	if c.bindTarget != "" && c.bindCert != "" {
		if err := e.st.AutofillBindCert(ctx, g.EntryID, c.bindTarget, c.bindCert); err != nil {
			e.log.Debug("autofill bind cert failed")
		}
	}
	e.hide(sec)
	e.at.Filled(ctx, g.EntryID, p.target)
	e.respond(ctx, deviceapi.AutofillResponse{RequestID: g.RequestID, Username: sec.Username, Password: sec.Password, OTP: sec.OTP})
}

func targetOf(q deviceapi.AutofillQuery) string {
	if q.WebDomain != "" {
		return strings.ToLower(q.WebDomain)
	}
	return deviceapi.FormatAppTarget(q.Package, q.User)
}

// wanted reads from an app's fields whether its form takes a password, a one-time code or both.
func wanted(fields []deviceapi.AutofillField) vault.AutofillWant {
	var w vault.AutofillWant
	for _, f := range fields {
		s := strings.ToLower(f.Hint + " " + f.Type)
		w.Password = w.Password || strings.Contains(s, "password")
		w.Code = w.Code || strings.Contains(s, "otp") || strings.Contains(s, "one-time-code")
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
