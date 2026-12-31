package serverapps

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/store/db"
)

// ProvedList is where a line of Popcan stands in a report.
type ProvedList string

const (
	ListWorks ProvedList = "works"
	ListFails ProvedList = "fails"
	ListLeft  ProvedList = "left"
)

// ProvedCode is a sentence of Popcan about what it did itself. The panel has the words.
type ProvedCode string

const (
	ProvedRuns     ProvedCode = "runs"
	ProvedSignIn   ProvedCode = "signin"
	ProvedReplaced ProvedCode = "replaced"
	ProvedPage     ProvedCode = "page"
	ProvedCopy     ProvedCode = "copy"
	ProvedInstall  ProvedCode = "install"
	ProvedRefused  ProvedCode = "refused"
	ProvedByHand   ProvedCode = "by-hand"
	ProvedKnown    ProvedCode = "known"
	ProvedNoTrial  ProvedCode = "no-trial"
	ProvedNoCopies ProvedCode = "no-copies"
	// ProvedOneSignIn is the sign-in with Popcan, ProvedSettings the first settings.
	ProvedOneSignIn ProvedCode = "one-signin"
	ProvedSettings  ProvedCode = "settings"
)

type ServerAppProved struct {
	List ProvedList `json:"list" enum:"works,fails,left"`
	Code ProvedCode `json:"code" enum:"runs,signin,replaced,page,copy,install,refused,by-hand,known,no-trial,no-copies,one-signin,settings"`
}

// proved turns what Popcan checked itself into lines of a report.
func (m *Manager) proved(ctx context.Context, app string, more []ServerAppProved) ([]ServerAppProved, error) {
	if slices.Contains(more, ServerAppProved{ListFails, ProvedRefused}) {
		return more, nil
	}
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return nil, err
	}
	if row == nil {
		return []ServerAppProved{{ListFails, ProvedInstall}}, nil
	}
	r, err := m.record(ctx, *row)
	if err != nil {
		return nil, err
	}
	if r.runs == nil || State(r.State) == Removed {
		return []ServerAppProved{{ListFails, ProvedInstall}}, nil
	}
	facts, err := m.facts(ctx, r)
	if err != nil {
		return nil, err
	}
	is := map[FactCode]ServerAppFact{}
	for _, f := range facts {
		is[f.Code] = f
	}
	out := []ServerAppProved{}
	add := func(list ProvedList, code ProvedCode) { out = append(out, ServerAppProved{list, code}) }
	switch is[FactRuns].State {
	case FactWorks:
		add(ListWorks, ProvedRuns)
	case FactFails:
		add(ListFails, ProvedRuns)
	}
	if r.runs.plan.Web != nil {
		in, owned := is[FactSignIn], is[FactOwned]
		first, err := m.firstPassword(ctx, app, r)
		if err != nil {
			return nil, err
		}
		switch {
		case owned.Why == "known" || first == FactFails:
			add(ListLeft, ProvedKnown)
		case in.State == FactWorks && owned.State == FactWorks:
			if !m.stillEnters(ctx, app, r) {
				add(ListLeft, ProvedSignIn)
				break
			}
			add(ListWorks, ProvedSignIn)
			if r.KnownChangedAt > 0 || first == FactWorks {
				add(ListWorks, ProvedReplaced)
			}
		case in.State == FactOff:
			add(ListLeft, ProvedByHand)
		default:
			add(ListLeft, ProvedSignIn)
		}
	}
	one, err := m.arranger.state(ctx, app)
	if err != nil {
		return nil, err
	}
	out = append(out, provedArranged(one)...)
	out = append(out, more...)
	made, tried := is[FactCopy], is[FactTrial]
	switch {
	case made.State == FactOff:
	case tried.State == FactFails, made.State == FactFails && made.Why == "unread":
		add(ListFails, ProvedCopy)
	case made.State == FactFails:
		add(ListLeft, ProvedNoCopies)
	case tried.State == FactWorks:
		add(ListWorks, ProvedCopy)
	default:
		add(ListLeft, ProvedNoTrial)
	}
	return out, nil
}

// provedArranged is what is known of the sign-in with Popcan and the first settings. What is not over yet is left out.
func provedArranged(is *ServerAppOneSignIn) []ServerAppProved {
	out := []ServerAppProved{}
	if is == nil {
		return out
	}
	switch is.State {
	case OneSignInOn:
		out = append(out, ServerAppProved{ListWorks, ProvedOneSignIn})
	case OneSignInFails:
		if !is.Open {
			out = append(out, ServerAppProved{ListFails, ProvedOneSignIn})
		}
	}
	made := func(s ServerAppSetting) bool { return s.State == SettingDone || s.State == SettingYours }
	switch {
	case slices.ContainsFunc(is.Settings, func(s ServerAppSetting) bool { return s.State == SettingFailed }):
		out = append(out, ServerAppProved{ListFails, ProvedSettings})
	case len(is.Settings) > 0 && !slices.ContainsFunc(is.Settings, func(s ServerAppSetting) bool { return !made(s) }):
		out = append(out, ServerAppProved{ListWorks, ProvedSettings})
	}
	return out
}

// stillEnters signs the owner in once more, since a recipe that worked elsewhere proves nothing here.
func (m *Manager) stillEnters(ctx context.Context, app string, r record) bool {
	if m.o.Dial == nil || State(r.State) != Running {
		return true
	}
	_, err := m.visits(ctx, app)
	return err == nil
}

// firstPassword works when the password a checked app came with is refused now, and fails while it still gets in.
func (m *Manager) firstPassword(ctx context.Context, app string, r record) (FactState, error) {
	if m.fileOfPack(ctx, app, r.runs.Tree) == nil || State(r.State) != Running {
		return FactOff, nil
	}
	at, t, err := m.enters(ctx, app)
	if err != nil || t.Enter == nil || t.Enter.Old == "" {
		return FactOff, nil
	}
	within, done := context.WithTimeout(ctx, enterFor)
	defer done()
	switch err := m.replaced(within, app, at, t); {
	case err == nil:
		return FactWorks, nil
	case errors.Is(err, ErrKnown):
		return FactFails, nil
	}
	return FactUnknown, ctx.Err()
}

// finish ends a setup with what Popcan knows itself. What an agent said meanwhile stays beside it.
func (m *Manager) finish(ctx context.Context, row db.ServerAppSetup, more []ServerAppProved) error {
	lines, err := m.proved(ctx, row.App, more)
	if err != nil {
		return err
	}
	out := ServerAppReport{Works: []string{}, Fails: []string{}, Left: []string{}, Offers: []ServerAppSetupOffer{}}
	if said := reportOf(row.Report); said != nil && said.At >= row.BeganAt {
		out = *said
	}
	out.Proved, out.At = lines, m.o.Now().Unix()
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	m.writes(ctx, row, SayReported, "")
	_, err = m.o.Store.Q.ServerAppSetupEnd(context.WithoutCancel(ctx), db.ServerAppSetupEndParams{Report: string(b), Guide: row.Guide, Now: out.At, App: row.App, Chat: row.Chat})
	m.ring()
	return err
}
