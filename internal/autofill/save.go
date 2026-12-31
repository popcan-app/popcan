package autofill

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/vault"
)

const (
	// saveWindow is under the 120 s the phone waits.
	saveWindow = 110 * time.Second
	answerWait = 10 * time.Second
	maxSaves   = 4
	maxPlaces  = 5

	errDeclined = "declined"

	caller   = "autofill"
	newLogin = "New login"
	refusal  = "Do not save it"
)

// Asks is the owner's answer to a question in the panel. The engine asks as an owner-only caller, so nobody answers for them.
type Asks interface {
	Request(ctx context.Context, c asks.Caller, r asks.Request) (asks.Ask, error)
	Wait(ctx context.Context, id string, most time.Duration) (asks.Ask, error)
	Withdraw(ctx context.Context, id string)
}

// keeps says whether a login typed there has a place to be bound to: an https site of the phone's own browser, or an app with
// its certificates. A login bound to the browser itself would be offered on every site.
func (q query) keeps(webDomain string) bool {
	if webDomain != "" {
		return q.host != ""
	}
	return deviceapi.ValidPackage(q.pkg) && q.pkg != traffic.Browser && len(q.signers) > 0
}

func (e *Engine) beginSave(ctx context.Context, s deviceapi.AutofillSave) {
	e.mu.Lock()
	_, going := e.saving[s.RequestID]
	if going || slices.Contains(e.recent, s.RequestID) || len(e.saving) >= maxSaves {
		e.mu.Unlock()
		return
	}
	hctx, cancel := context.WithTimeout(ctx, e.window)
	e.saving[s.RequestID] = cancel
	e.mu.Unlock()
	go func() {
		defer func() { _ = recover() }()
		defer func() {
			cancel()
			e.mu.Lock()
			delete(e.saving, s.RequestID)
			e.mu.Unlock()
			e.forget(s.RequestID)
		}()
		code := e.save(hctx, s)
		rctx, done := context.WithTimeout(context.WithoutCancel(ctx), answerWait)
		defer done()
		e.respond(rctx, deviceapi.AutofillResponse{RequestID: s.RequestID, Error: code})
	}()
}

func (e *Engine) cancelSave(requestID string) {
	e.mu.Lock()
	cancel := e.saving[requestID]
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// save keeps one typed login and answers with the code of the refusal, empty when it is in Stash.
func (e *Engine) save(ctx context.Context, s deviceapi.AutofillSave) string {
	q := parseQuery(s.Package, s.User, s.Signers, s.WebDomain)
	machine, ok := e.at.Open(ctx)
	if !ok || !q.keeps(s.WebDomain) {
		return errNotAllowed
	}
	var typed deviceapi.AutofillTyped
	if err := e.fl.Do(ctx, func(c *deviceapi.Client) (err error) {
		typed, err = c.AutofillTake(ctx, s.RequestID)
		return err
	}); err != nil {
		e.log.Debug("autofill take failed", "code", deviceapi.Code(err))
		return errNotAllowed
	}
	e.hide(vault.AutofillSecret{Password: typed.Password})
	recs, err := e.st.AutofillRecords(ctx)
	if err != nil {
		e.log.Debug("autofill records failed")
		return errNotAllowed
	}
	name := textcap.Line(typed.Username, 300)
	known := match(q, recs)
	if name != "" {
		known = slices.DeleteFunc(known, func(c candidate) bool {
			return !strings.EqualFold(c.rec.Username, name) && !strings.EqualFold(c.rec.Email, name)
		})
	}
	ids := make([]string, 0, len(known))
	for _, c := range known {
		ids = append(ids, c.rec.ID)
	}
	// Only the owner's own tap learns at once that a password is known: anybody else could try passwords until one is.
	sure := machine == "" && len(e.who(ctx, q.pkg, q.user)) == 0
	if sure && e.st.AutofillHolds(ctx, ids, typed.Password) != "" {
		return ""
	}
	known = slices.DeleteFunc(known, func(c candidate) bool { return !c.rec.Takes })
	if here := slices.DeleteFunc(slices.Clone(known), func(c candidate) bool { return !q.at(c.rec, false) }); name != "" && len(here) == 1 {
		known = here
	}
	in := vault.AutofillTyped{Username: name, Password: typed.Password, At: deviceapi.FormatAppTarget(q.pkg, q.user)}
	if q.host != "" {
		in.Site, in.Name = q.host, strings.TrimPrefix(q.host, "www.")
	} else {
		in.App, in.Cert = in.At, slices.Min(q.signers)
		in.Name = textcap.Line(e.appName(ctx, in.App), 200)
		if in.Name == "" {
			in.Name = q.pkg
		}
	}
	var into candidate
	switch {
	case !sure || len(known) > 1 || len(known) == 1 && (name == "" || q.host != "" && !q.at(known[0].rec, true)):
		if into, ok = e.whereTo(ctx, s.RequestID, q, name, machine, known); !ok {
			return errDeclined
		}
		if into.rec.ID != "" && e.st.AutofillHolds(ctx, []string{into.rec.ID}, typed.Password) != "" {
			return ""
		}
	case len(known) == 1:
		into = known[0]
	}
	in.Into, in.BindTarget = into.rec.ID, into.bindTarget
	if _, err := e.st.AutofillSave(ctx, in, vault.StashActor{Kind: "you", Name: machine}); err != nil {
		e.log.Warn("a login typed on the phone was not saved")
		return errNotAllowed
	}
	return ""
}

// whereTo asks the owner in the panel whether and where to save. The zero candidate is a new login.
func (e *Engine) whereTo(ctx context.Context, requestID string, q query, name, machine string, known []candidate) (candidate, bool) {
	if e.asks == nil {
		return candidate{}, false
	}
	const title = "Save a login"
	place := "the app " + q.pkg
	if app := textcap.Line(e.appName(ctx, deviceapi.FormatAppTarget(q.pkg, q.user)), 80); app != "" && !strings.HasPrefix(app, q.pkg) {
		place = "the app " + textcap.Quote(app, 80) + " (" + q.pkg + ")"
	}
	if q.host != "" {
		place = textcap.Line(q.host, 255)
	}
	body := "A password"
	if name != "" {
		body += " for " + textcap.Quote(name, 80)
	}
	body += " was typed on the phone in " + place
	if q.user > 0 {
		body += ", in " + e.profile(ctx, q.user)
	}
	body += "."
	if machine != "" {
		body += " The phone is on the machine " + textcap.Quote(machine, 80) + "."
	}
	known = known[:min(len(known), maxPlaces)]
	to := map[string]candidate{newLogin: {}}
	var names []string
	for _, c := range known {
		label := textcap.Line(c.rec.Label, 80)
		if c.rec.Username != "" {
			label += " · " + textcap.Line(c.rec.Username, 80)
		}
		base := label
		for n := 2; label == refusal || label == newLogin || slices.Contains(names, label); n++ {
			label = base + " (" + strconv.Itoa(n) + ")"
		}
		to[label], names = c, append(names, label)
	}
	a, err := e.asks.Request(ctx, asks.Caller{Key: caller, Label: "Stash", OnlyOwner: true, Own: true}, asks.Request{
		Kind: asks.KindQuestion, Action: title + "\n" + requestID, Title: title, Body: body + " Where should it be saved?", Options: append(names, newLogin, refusal), TTL: e.window, Once: true,
	})
	if err != nil {
		return candidate{}, false
	}
	if a.Status == asks.StatusPending {
		id := a.ID
		if a, err = e.asks.Wait(ctx, id, e.window); err != nil || a.Status == asks.StatusPending {
			e.asks.Withdraw(context.WithoutCancel(ctx), id)
		}
	}
	if err != nil || a.Status != asks.StatusAnswered {
		return candidate{}, false
	}
	c, ok := to[a.Answer]
	return c, ok
}
