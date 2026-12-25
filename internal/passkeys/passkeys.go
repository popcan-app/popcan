// Package passkeys is the server half of the device passkeys protocol: it keeps the credential keys in Stash, offers
// their metadata to the device on connect and on change, and answers a WebAuthn create or sign-in only after the owner
// approves. No private key, signature or client-data hash is ever logged.
package passkeys

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/vault"
)

const (
	// Feature is the device feature that turns the passkeys protocol on.
	Feature = "passkeys"

	// requestWindow bounds one create or sign-in, under the device's 120 s before it cancels on its own.
	requestWindow = 110 * time.Second
	resyncEvery   = 5 * time.Minute
	resubEvery    = 5 * time.Second
	answerWait    = 10 * time.Second

	maxInflight = 16
	maxRecent   = 256

	// errCancelled and the rest are the closed set the device maps back to a WebAuthn error.
	errCancelled    = "cancelled"
	errNotAllowed   = "not_allowed"
	errExcluded     = "excluded"
	errNotSupported = "not_supported"

	caller = "passkeys"
)

// Fleet is the device connection the engine syncs and answers over.
type Fleet interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error)
}

// Stash keeps the credential keys. It holds the private key; the engine never sees it.
type Stash interface {
	Passkeys(ctx context.Context) ([]deviceapi.Passkey, error)
	PasskeyPlaces(ctx context.Context, rpID, username string, user int) ([]vault.PasskeyPlace, error)
	CreatePasskey(ctx context.Context, in deviceapi.PasskeyCreate, into string, by vault.StashActor) (vault.PasskeyCreated, error)
	ForgetPasskey(ctx context.Context, c vault.PasskeyCreated, by vault.StashActor) error
	SignPasskey(ctx context.Context, credentialID, rpID string, user int, clientDataHash []byte, by vault.StashActor) (vault.PasskeyAssertion, error)
}

// Approvals is the owner's yes to a security action. The engine asks as an owner-only caller, so no standing grant,
// automatic approval or client chat ever answers for the owner.
type Approvals interface {
	Request(ctx context.Context, c asks.Caller, r asks.Request) (asks.Ask, error)
	Wait(ctx context.Context, id string, max time.Duration) (asks.Ask, error)
	// Withdraw takes back a request nobody waits for any more.
	Withdraw(ctx context.Context, id string)
}

type Options struct {
	Stash Stash
	Fleet Fleet
	Asks  Approvals
	// Profile names an Android profile in a question.
	Profile func(ctx context.Context, user int) string
	Log     *slog.Logger
	Now     func() time.Time
	Every   time.Duration
	Resub   time.Duration
	Window  time.Duration
}

type Engine struct {
	st      Stash
	fl      Fleet
	asks    Approvals
	profile func(ctx context.Context, user int) string
	log     *slog.Logger
	now     func() time.Time
	every   time.Duration
	resub   time.Duration
	window  time.Duration
	kick    chan struct{}

	mu       sync.Mutex
	watched  bool
	inflight map[string]context.CancelFunc
	recent   []string
}

func New(o Options) *Engine {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Every <= 0 {
		o.Every = resyncEvery
	}
	if o.Resub <= 0 {
		o.Resub = resubEvery
	}
	if o.Window <= 0 {
		o.Window = requestWindow
	}
	if o.Profile == nil {
		o.Profile = func(_ context.Context, user int) string { return "the Android profile " + strconv.Itoa(user) }
	}
	return &Engine{
		st: o.Stash, fl: o.Fleet, asks: o.Asks, profile: o.Profile, log: o.Log, now: o.Now, every: o.Every, resub: o.Resub, window: o.Window,
		kick: make(chan struct{}, 1), inflight: map[string]context.CancelFunc{},
	}
}

// Kick asks for a resync, after a passkey is removed or added from the owner panel.
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(e.every)
	defer t.Stop()
	again := time.NewTicker(e.resub)
	defer again.Stop()
	e.watch(ctx)
	e.sync(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.watch(ctx)
			e.sync(ctx)
		case <-e.kick:
			e.sync(ctx)
		case <-again.C:
			if e.watch(ctx) {
				e.sync(ctx)
			}
		}
	}
}

// watch listens to the phone unless it already does, and says whether it began just now.
func (e *Engine) watch(ctx context.Context) bool {
	e.mu.Lock()
	if e.watched {
		e.mu.Unlock()
		return false
	}
	ch, stop, err := e.fl.Subscribe(ctx)
	if err != nil {
		e.mu.Unlock()
		return false
	}
	e.watched = true
	e.mu.Unlock()
	go e.listen(ctx, ch, stop)
	return true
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
		e.sync(ctx)
	case deviceapi.EventPasskeyCreate:
		if p, err := deviceapi.DecodePasskeyCreate(ev.Data); err == nil {
			e.begin(ctx, p.RequestID, func(hctx context.Context) { e.handleCreate(hctx, p) })
		}
	case deviceapi.EventPasskeyGet:
		if p, err := deviceapi.DecodePasskeyGet(ev.Data); err == nil {
			e.begin(ctx, p.RequestID, func(hctx context.Context) { e.handleGet(hctx, p) })
		}
	case deviceapi.EventPasskeyCancel:
		if r, err := deviceapi.DecodeRequestRef(ev.Data); err == nil {
			e.cancel(r.RequestID)
		}
	}
}

// begin starts a handler for one request. A requestId already in flight or lately answered is dropped (replay defence),
// and the number of concurrent requests is bounded.
func (e *Engine) begin(ctx context.Context, requestID string, run func(context.Context)) {
	e.mu.Lock()
	if _, ok := e.inflight[requestID]; ok || slices.Contains(e.recent, requestID) || len(e.inflight) >= maxInflight {
		e.mu.Unlock()
		return
	}
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.window)
	stop := context.AfterFunc(ctx, cancel)
	e.inflight[requestID] = cancel
	e.mu.Unlock()
	go func() {
		defer func() { _ = recover() }()
		defer stop()
		defer e.finish(requestID)
		run(hctx)
	}()
}

func (e *Engine) finish(requestID string) {
	e.mu.Lock()
	if cancel, ok := e.inflight[requestID]; ok {
		cancel()
		delete(e.inflight, requestID)
	}
	e.recent = append(e.recent, requestID)
	if len(e.recent) > maxRecent {
		e.recent = e.recent[len(e.recent)-maxRecent:]
	}
	e.mu.Unlock()
}

func (e *Engine) cancel(requestID string) {
	e.mu.Lock()
	cancel := e.inflight[requestID]
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (e *Engine) handleCreate(ctx context.Context, p deviceapi.PasskeyCreate) {
	into, ok := e.place(ctx, p)
	if !ok {
		e.refuse(ctx, p.RequestID, reason(ctx))
		return
	}
	res, err := e.st.CreatePasskey(ctx, p, into, actor())
	if err != nil {
		e.refuse(ctx, p.RequestID, createError(err))
		return
	}
	err = e.respond(ctx, deviceapi.PasskeyResponse{
		RequestID:          p.RequestID,
		CredentialID:       res.CredentialID,
		AttestationObject:  b64(res.AttestationObject),
		AuthenticatorData:  b64(res.AuthenticatorData),
		PublicKey:          b64(res.PublicKey),
		PublicKeyAlgorithm: res.Alg,
	})
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerWait)
	defer cancel()
	if deviceapi.Code(err) == "nothing_pending" {
		if err := e.st.ForgetPasskey(ctx, res, actor()); err != nil {
			e.log.Warn("a passkey no app took stays in Stash")
		}
	}
	e.sync(ctx)
}

func (e *Engine) handleGet(ctx context.Context, p deviceapi.PasskeyGet) {
	hash, ok := p.Hash()
	if !ok || len(hash) == 0 {
		e.refuse(ctx, p.RequestID, errNotAllowed)
		return
	}
	if !e.offered(ctx, p) {
		e.refuse(ctx, p.RequestID, errNotAllowed)
		return
	}
	if ok := e.approve(ctx, p.RequestID, "Sign in with a passkey", e.asker(ctx, p.Package, p.AndroidUser)+" asked to sign in with a passkey for "+site(p.RPID)+"."); !ok {
		e.refuse(ctx, p.RequestID, reason(ctx))
		return
	}
	a, err := e.st.SignPasskey(ctx, p.CredentialID, p.RPID, p.AndroidUser, hash, actor())
	if err != nil {
		e.refuse(ctx, p.RequestID, errNotAllowed)
		return
	}
	_ = e.respond(ctx, deviceapi.PasskeyResponse{
		RequestID:         p.RequestID,
		AuthenticatorData: b64(a.AuthenticatorData),
		Signature:         b64(a.Signature),
		UserHandle:        a.UserHandle,
	})
}

// asker names the app by its package: the name an app shows is its own choice and may be that of another app.
func (e *Engine) asker(ctx context.Context, pkg string, user int) string {
	who := "The app " + pkg
	if !deviceapi.ValidPackage(pkg) {
		who = "An app the phone did not name"
	}
	if user > 0 {
		who += " in " + e.profile(ctx, user)
	}
	return who
}

// offered is false for a passkey of a login that belongs to other profiles: the owner is not asked about it.
func (e *Engine) offered(ctx context.Context, p deviceapi.PasskeyGet) bool {
	list, err := e.st.Passkeys(ctx)
	return err == nil && !slices.ContainsFunc(list, func(k deviceapi.Passkey) bool {
		return k.ID == p.CredentialID && len(k.Users) > 0 && !slices.Contains(k.Users, p.AndroidUser)
	})
}

func site(rpID string) string { return textcap.Line(rpID, 255) }

const (
	newLogin  = "New login"
	refusal   = "Do not create it"
	maxPlaces = 5
)

// place asks the owner whether a passkey may be made and, when Stash has logins of the site, in which of them it is saved.
// The first answer is the suggested one: the only login that fits, or else a new one.
func (e *Engine) place(ctx context.Context, p deviceapi.PasskeyCreate) (into string, ok bool) {
	const title = "Register a passkey"
	body := e.asker(ctx, p.Package, p.AndroidUser) + " asked to create a passkey for " + site(p.RP.ID) + "."
	places, err := e.st.PasskeyPlaces(ctx, p.RP.ID, p.User.Name, p.AndroidUser)
	if err != nil {
		return "", false
	}
	if len(places) == 0 {
		return "", e.approve(ctx, p.RequestID, title, body)
	}
	places = places[:min(len(places), maxPlaces)]
	ids := map[string]string{newLogin: ""}
	var names []string
	for _, l := range places {
		name := textcap.Line(l.Name, 80)
		if l.Username != "" {
			name += " · " + textcap.Line(l.Username, 80)
		}
		base := name
		for n := 2; name == refusal || name == newLogin || slices.Contains(names, name); n++ {
			name = base + " (" + strconv.Itoa(n) + ")"
		}
		ids[name], names = l.ID, append(names, name)
	}
	at := 0
	if places[0].Fits && (len(places) == 1 || !places[1].Fits) {
		at = 1
	}
	options := append(slices.Insert(names, at, newLogin), refusal)
	a, ok := e.ask(ctx, asks.Request{Kind: asks.KindQuestion, Action: title + "\n" + p.RequestID, Title: title, Body: body + " Where should it be saved?", Options: options, TTL: e.window, Once: true})
	if !ok || a.Status != asks.StatusAnswered {
		return "", false
	}
	into, ok = ids[a.Answer]
	return into, ok
}

// approve asks the owner and waits for the answer. The caller is owner-only, so the request always waits for the owner:
// an automatic approval, a standing grant, or a client chat never signs on their behalf.
func (e *Engine) approve(ctx context.Context, key, title, body string) bool {
	a, ok := e.ask(ctx, asks.Request{Kind: asks.KindConfirm, Action: title + "\n" + key, Title: title, Body: body, TTL: e.window, Once: true})
	return ok && a.Status == asks.StatusAllowed
}

func (e *Engine) ask(ctx context.Context, r asks.Request) (asks.Ask, bool) {
	a, err := e.asks.Request(ctx, asks.Caller{Key: caller, Label: "Passkeys", OnlyOwner: true, Own: true}, r)
	if err != nil {
		return a, false
	}
	if a.Status == asks.StatusPending {
		id := a.ID
		a, err = e.asks.Wait(ctx, id, e.window)
		if err != nil || a.Status == asks.StatusPending {
			e.asks.Withdraw(context.WithoutCancel(ctx), id)
		}
	}
	return a, err == nil
}

func (e *Engine) sync(ctx context.Context) {
	list, err := e.st.Passkeys(ctx)
	if err != nil {
		return
	}
	err = e.fl.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(Feature) {
			return nil
		}
		_, err := c.PasskeysSync(ctx, deviceapi.Passkeys{Passkeys: list})
		return err
	})
	if err != nil {
		e.log.Debug("passkeys sync failed", "code", deviceapi.Code(err))
	}
}

// respond waits for the phone's word on the answer, also when the request ended meanwhile: it says whether the app got it.
func (e *Engine) respond(ctx context.Context, resp deviceapi.PasskeyResponse) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerWait)
	defer cancel()
	err := e.fl.Do(ctx, func(c *deviceapi.Client) error { return c.PasskeyRespond(ctx, resp) })
	if err != nil {
		e.log.Debug("passkey respond failed", "code", deviceapi.Code(err))
	}
	return err
}

func (e *Engine) refuse(ctx context.Context, requestID, code string) {
	_ = e.respond(ctx, deviceapi.PasskeyResponse{RequestID: requestID, Error: code})
}

func actor() vault.StashActor { return vault.StashActor{Kind: "you"} }

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// reason maps a cancelled context to the device's error: a timeout or a passkey.cancel becomes cancelled, a refusal
// becomes not_allowed.
func reason(ctx context.Context) string {
	if ctx.Err() != nil {
		return errCancelled
	}
	return errNotAllowed
}

func createError(err error) string {
	switch {
	case errors.Is(err, vault.ErrExcluded):
		return errExcluded
	case errors.Is(err, vault.ErrUnsupported):
		return errNotSupported
	default:
		return errNotAllowed
	}
}
