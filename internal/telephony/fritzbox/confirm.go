package fritzbox

import (
	"cmp"
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
)

// Way is how a confirmation is given.
type Way string

const (
	// WayPhone dials the code on Popcan's own telephone on the box.
	WayPhone Way = "phone"
	// WayCode is a code of an authenticator app.
	WayCode Way = "code"
	// WayPress is a person at the box.
	WayPress Way = "press"
)

const (
	limitAlone = 40 * time.Second
	limitPress = 110 * time.Second
	askEvery   = time.Second
)

// Confirmer gives confirmations. Ready is asked before anything on the box is started and says no when nobody would answer.
type Confirmer interface {
	Ready(ctx context.Context) (Way, error)
	Dial(ctx context.Context, code string) error
	Code(ctx context.Context) (string, error)
	// Waiting hears that the box waits for a press until then.
	Waiting(ctx context.Context, until time.Time)
}

// Keeper keeps the failed confirmations of a box over a restart.
type Keeper interface {
	Tries(ctx context.Context, host string) Tries
	SetTries(ctx context.Context, host string, t Tries)
}

// Ask is what the box offers for one confirmation. Refused is why it began none.
type Ask struct {
	Dial    string
	Button  bool
	Code    bool
	Refused string
}

// dialled lets nothing through that could be a number of somebody.
var dialled = regexp.MustCompile(`^\*1[0-9]{3,6}$`)

// ParseAsk reads a list like "button,dtmf;*13822".
func ParseAsk(s string) Ask {
	var a Ask
	if len(s) > 200 {
		return a
	}
	for m := range strings.SplitSeq(s, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(m), ";")
		switch name {
		case "button":
			a.Button = true
		case "dtmf":
			if dialled.MatchString(value) {
				a.Dial = value
			}
		case "googleauth":
			a.Code = true
		case "starterror":
			a.Refused = cmp.Or(value, "unknown")
		}
	}
	return a
}

func (a Ask) allows(w Way) bool {
	switch w {
	case WayPhone:
		return a.Dial != ""
	case WayCode:
		return a.Code
	case WayPress:
		return a.Button
	}
	return false
}

type venue interface {
	state(ctx context.Context) (done, over bool, err error)
	code(ctx context.Context, code string) error
	cancel(ctx context.Context)
}

type confirming struct {
	Confirmer
	way  Way
	free func()
}

// ready takes the one place for a confirmation and says whether one may be started. free gives the place back.
func (b *Box) ready(ctx context.Context) (confirming, error) {
	var by Confirmer
	if b.o.Confirmer != nil {
		by = b.o.Confirmer(b.cred)
	}
	if by == nil {
		return confirming{}, fault(FaultConfirmNobody, telephony.ErrRejected)
	}
	select {
	case b.confirming <- struct{}{}:
	case <-ctx.Done():
		return confirming{}, fault(FaultConfirmBusy, telephony.ErrRejected)
	}
	free := func() { <-b.confirming }
	if ctx.Err() != nil {
		free()
		return confirming{}, fault(FaultConfirmBusy, telephony.ErrRejected)
	}
	if until := b.o.Keeper.Tries(ctx, b.cred.Host).Held(b.o.Now()); !until.IsZero() {
		free()
		return confirming{}, faultUntil(FaultConfirmHeld, telephony.ErrRejected, until)
	}
	way, err := by.Ready(ctx)
	if err != nil || !slices.Contains([]Way{WayPhone, WayCode, WayPress}, way) {
		free()
		return confirming{}, fault(FaultConfirmNobody, telephony.ErrRejected)
	}
	return confirming{by, way, free}, nil
}

// count notes a confirmation as failed before it begins, so that one a stopped server left behind counts too.
func (b *Box) count(ctx context.Context) time.Time {
	at := b.o.Now()
	b.o.Keeper.SetTries(ctx, b.cred.Host, b.o.Keeper.Tries(ctx, b.cred.Host).Failed(at))
	return at
}

func (b *Box) uncount(ctx context.Context, at time.Time) {
	ctx = context.WithoutCancel(ctx)
	b.o.Keeper.SetTries(ctx, b.cred.Host, b.o.Keeper.Tries(ctx, b.cred.Host).without(at))
}

// fail ends a confirmation there; it counts from now on instead of from its beginning.
func (b *Box) fail(ctx context.Context, v venue, began time.Time) time.Time {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	v.cancel(ctx)
	at := b.o.Now()
	b.o.Keeper.SetTries(ctx, b.cred.Host, b.o.Keeper.Tries(ctx, b.cred.Host).without(began).Failed(at))
	return at
}

// notBegun is why the box began no confirmation. A box that is blocked is left alone for as long as that can last.
func (b *Box) notBegun(ctx context.Context, a Ask) error {
	switch a.Refused {
	case "91":
		return fault(FaultConfirmBusy, telephony.ErrRejected)
	case "92":
		at, tries := b.o.Now(), Tries(nil)
		for range MaxFailed {
			tries = tries.Failed(at)
		}
		b.o.Keeper.SetTries(context.WithoutCancel(ctx), b.cred.Host, tries)
		return faultUntil(FaultConfirmBlocked, telephony.ErrRejected, at.Add(LockedFor))
	}
	return fault(FaultBox, telephony.ErrProvider)
}

// confirm answers a confirmation that runs on the box. One that fails is ended there and counted.
func (b *Box) confirm(ctx context.Context, c confirming, a Ask, v venue, began time.Time) error {
	err := b.answer(ctx, c, a, v)
	if err != nil {
		b.fail(ctx, v, began)
		return err
	}
	b.uncount(ctx, began)
	return nil
}

func (b *Box) answer(ctx context.Context, c confirming, a Ask, v venue) error {
	if !a.allows(c.way) {
		return fault(FaultConfirmNobody, telephony.ErrRejected)
	}
	limit := limitAlone
	if c.way == WayPress {
		limit = limitPress
	}
	end := b.o.Now().Add(limit)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	switch c.way {
	case WayPhone:
		if c.Dial(ctx, a.Dial) != nil {
			return fault(FaultConfirmNobody, telephony.ErrRejected)
		}
	case WayCode:
		code, err := c.Code(ctx)
		if err != nil {
			return fault(FaultConfirmNobody, telephony.ErrRejected)
		}
		if err := v.code(ctx, code); err != nil {
			return err
		}
	case WayPress:
		c.Waiting(ctx, end)
	}
	for {
		done, over, err := v.state(ctx)
		switch {
		case err != nil && ctx.Err() != nil:
			return fault(FaultConfirmExpired, telephony.ErrRejected)
		case err != nil:
			return err
		case done:
			return nil
		case over, !b.o.Now().Before(end), b.o.Wait(ctx, askEvery) != nil:
			return fault(FaultConfirmExpired, telephony.ErrRejected)
		}
	}
}

type twofactor struct {
	Done   loose `json:"done"`
	Active loose `json:"active"`
}

func (b *Box) twofactor(ctx context.Context, sid, field, value string) (twofactor, error) {
	var t twofactor
	err := b.ask(ctx, "/twofactor.lua", sid, url.Values{field: {value}}, &t)
	return t, err
}

type sidVenue struct {
	b   *Box
	sid string
}

func (v sidVenue) state(ctx context.Context) (done, over bool, err error) {
	t, err := v.b.twofactor(ctx, v.sid, "tfa_active", "")
	return bool(t.Done), !bool(t.Active), err
}

func (v sidVenue) code(ctx context.Context, code string) error {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return fault(FaultConfirmNobody, telephony.ErrRejected)
	}
	_, err := v.b.twofactor(ctx, v.sid, "tfa_googleauth", code)
	return err
}

func (v sidVenue) cancel(ctx context.Context) {
	if v.sid != "" {
		_, _ = v.b.twofactor(ctx, v.sid, "tfa_cancel", "")
	}
}
