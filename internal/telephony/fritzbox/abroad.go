package fritzbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
)

var phoneIndex = regexp.MustCompile(`^[0-9]{1,3}$`)

type domestic struct {
	Index word `json:"idx"`
	Name  word `json:"Name"`
	Only  word `json:"NationalCallsOnly"`
}

// AllowAbroad lifts the rule by which the box lets a new telephone call only numbers of its own country. A box that was
// not told its country takes every number with one for a call abroad. The rule of other telephones stays.
func (b *Box) AllowAbroad(ctx context.Context, user string) error {
	have, err := b.Phones(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(have, func(p Phone) bool { return p.User == user && user != "" })
	if i < 0 {
		return fault(FaultRefused, telephony.ErrRejected)
	}
	name := have[i].Name
	if _, held, err := b.national(ctx, name); err != nil || !held {
		return err
	}
	if err := b.applyNational(ctx, name); err != nil {
		return err
	}
	if _, held, err := b.national(ctx, name); err != nil {
		return err
	} else if held {
		return fault(FaultRefused, telephony.ErrRejected)
	}
	return nil
}

// national is what the page sends to lift the rule of the telephone with this name, and whether it has the rule.
func (b *Box) national(ctx context.Context, name string) (url.Values, bool, error) {
	rules, err := b.domestic(ctx)
	if err != nil {
		return nil, false, err
	}
	form, ours, held := url.Values{"apply_national": {""}}, 0, false
	for _, r := range rules {
		if !phoneIndex.MatchString(string(r.Index)) {
			return nil, false, fault(FaultBox, telephony.ErrProvider)
		}
		if string(r.Name) == name {
			ours++
			held = r.Only == "1"
			continue
		}
		if r.Only == "1" {
			form.Set("voipext"+string(r.Index), string(r.Index))
		}
	}
	if ours != 1 {
		return nil, false, fault(FaultRefused, telephony.ErrRejected)
	}
	return form, held, nil
}

func (b *Box) domestic(ctx context.Context) ([]domestic, error) {
	a, _, err := b.page(ctx, url.Values{"page": {"phoneline"}}, false)
	if err != nil {
		return nil, err
	}
	var d struct {
		Security struct {
			National struct {
				Values []domestic `json:"values"`
			} `json:"nationalCalls"`
		} `json:"security"`
	}
	if a.PID != "phoneline" || json.Unmarshal(a.Data, &d) != nil {
		return nil, fault(FaultOld, telephony.ErrRejected)
	}
	return d.Security.National.Values, nil
}

// applyNational reads the rules anew before each step, because the form also sets those of all other telephones.
func (b *Box) applyNational(ctx context.Context, name string) error {
	c, err := b.ready(ctx)
	if err != nil {
		return err
	}
	defer c.free()
	stays := context.WithoutCancel(ctx)
	send := func(form url.Values, once bool) (string, string, string, error) {
		form.Set("page", "phoneline")
		a, sid, err := b.page(stays, form, once)
		var d struct {
			Applied word `json:"apply_national"`
			Ask     word `json:"twofactor"`
		}
		if err == nil && json.Unmarshal(a.Data, &d) != nil {
			err = fault(FaultBox, telephony.ErrProvider)
		}
		return string(d.Applied), string(d.Ask), sid, err
	}
	form, held, err := b.national(ctx, name)
	if err != nil || !held {
		return err
	}
	began := b.count(ctx)
	applied, asked, sid, err := send(form, false)
	switch {
	case err != nil && errors.Is(maySent(err), telephony.ErrUnsure):
		b.fail(ctx, sidVenue{b, sid}, began)
	case err != nil || applied != "twofactor":
		b.uncount(ctx, began)
	default:
		if err := b.confirm(ctx, c, ParseAsk(asked), sidVenue{b, sid}, began); err != nil {
			return err
		}
		if form, held, err = b.national(stays, name); err != nil || !held {
			return err
		}
		form.Set("confirmed", "")
		form.Set("twofactor", "")
		if applied, _, sid, err = send(form, true); err == nil && applied == "twofactor" {
			b.fail(ctx, sidVenue{b, sid}, time.Time{})
		}
	}
	switch {
	case err != nil:
		return err
	case applied != "ok":
		return fault(FaultRefused, telephony.ErrRejected)
	}
	return nil
}
