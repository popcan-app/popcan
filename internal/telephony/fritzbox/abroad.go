package fritzbox

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"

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
	rules, err := b.domestic(ctx)
	if err != nil {
		return err
	}
	form, ours, held := url.Values{"apply_national": {""}}, 0, false
	for _, r := range rules {
		if !phoneIndex.MatchString(string(r.Index)) {
			return fault(FaultBox, telephony.ErrProvider)
		}
		if string(r.Name) == have[i].Name {
			ours++
			held = r.Only == "1"
			continue
		}
		if r.Only == "1" {
			form.Set("voipext"+string(r.Index), string(r.Index))
		}
	}
	switch {
	case ours != 1:
		return fault(FaultRefused, telephony.ErrRejected)
	case !held:
		return nil
	}
	if err := b.applyNational(ctx, form); err != nil {
		return err
	}
	if rules, err = b.domestic(ctx); err != nil {
		return err
	}
	if slices.ContainsFunc(rules, func(r domestic) bool { return string(r.Name) == have[i].Name && r.Only == "1" }) {
		return fault(FaultRefused, telephony.ErrRejected)
	}
	return nil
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

func (b *Box) applyNational(ctx context.Context, form url.Values) error {
	c, err := b.ready(ctx)
	if err != nil {
		return err
	}
	defer c.free()
	ctx = context.WithoutCancel(ctx)
	send := func(more ...string) (string, string, string, error) {
		f := url.Values{"page": {"phoneline"}}
		for k, v := range form {
			f[k] = v
		}
		for _, k := range more {
			f.Set(k, "")
		}
		a, sid, err := b.page(ctx, f, true)
		var d struct {
			Applied word `json:"apply_national"`
			Ask     word `json:"twofactor"`
		}
		if err == nil && json.Unmarshal(a.Data, &d) != nil {
			err = fault(FaultBox, telephony.ErrProvider)
		}
		return string(d.Applied), string(d.Ask), sid, err
	}
	began := b.count(ctx)
	applied, asked, sid, err := send()
	if err != nil || applied != "twofactor" {
		b.uncount(ctx, began)
	} else {
		if err := b.confirm(ctx, c, ParseAsk(asked), sidVenue{b, sid}, began); err != nil {
			return err
		}
		applied, _, _, err = send("confirmed", "twofactor")
	}
	switch {
	case err != nil:
		return err
	case applied != "ok":
		return fault(FaultRefused, telephony.ErrRejected)
	}
	return nil
}
