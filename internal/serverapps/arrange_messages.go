package serverapps

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// postKinds are what apps write, each with its way to Popcan.
var postKinds = []struct {
	kind appposts.Kind
	way  string
}{{appposts.Message, spec.WayMessages}, {appposts.Mail, spec.WayMail}}

// waysOpen are the states of a way whose setting up is not done.
var waysOpen = []appposts.State{appposts.Wanted, appposts.Begun, appposts.Failed}

func (w *work) triesWays() bool { return w.d.Arrange != nil && w.d.Arrange.Try }

func hasTry(s spec.Sending) bool { return s.Try != nil }

// withWays opens the ways for what the plan of a slot sends, or what the owner enters in the app by hand.
func (m *Manager) withWays(ctx context.Context, s *run.Slot, machine string) error {
	if m.o.Ways == nil || machine != "" {
		return nil
	}
	open := []string{}
	for _, k := range postKinds {
		is := len(s.Plan.Sendings(k.way)) > 0
		if !is {
			w, err := m.o.Ways.Way(ctx, s.Plan.App, k.kind)
			if err != nil {
				return err
			}
			// By hand it becomes Working with the first one that arrives, and has to stay open.
			is = w.State == appposts.Hand || w.State == appposts.Working
		}
		if is {
			open = append(open, k.way)
		}
	}
	s.Plan = s.Plan.WithWays(open...)
	for name, value := range spec.GivenMail(s.Plan.App) {
		if !slices.Contains(s.Plan.Given(), name) {
			continue
		}
		if s.Given == nil {
			s.Given = map[string]string{}
		}
		s.Given[name] = value
	}
	return nil
}

func (m *Manager) waysTroubled(ctx context.Context, app string, p spec.Plan, machine string) (bool, error) {
	if m.o.Ways == nil || machine != "" {
		return false, nil
	}
	for _, k := range postKinds {
		if len(p.Sendings(k.way)) == 0 {
			continue
		}
		w, err := m.o.Ways.Way(ctx, app, k.kind)
		if err != nil || slices.Contains(waysOpen, w.State) {
			return err == nil, err
		}
	}
	return false, nil
}

// waysAgain has the app asked again: older data may have older settings, and an app that begins empty has none.
func (m *Manager) waysAgain(ctx context.Context, app string, p spec.Plan) error {
	return m.waysWanted(ctx, app, p, appposts.Begun, appposts.Waiting, appposts.Working, appposts.Failed, appposts.Yours)
}

// waysWanted has the ways in one of the states set up again. What the owner entered by hand they have to enter again.
func (m *Manager) waysWanted(ctx context.Context, app string, p spec.Plan, from ...appposts.State) error {
	if m.o.Ways == nil {
		return nil
	}
	for _, k := range postKinds {
		w, err := m.o.Ways.Way(ctx, app, k.kind)
		switch {
		case err != nil || !slices.Contains(from, w.State):
		case len(p.Sendings(k.way)) == 0:
			err = m.o.Ways.SetWay(ctx, app, k.kind, appposts.Hand, "")
		default:
			err = m.o.Ways.SetWay(ctx, app, k.kind, appposts.Wanted, "")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// sends has the app write to Popcan. What goes wrong there stands at the way alone: the app itself is well.
func (x *arranging) sends(ctx context.Context) error {
	if x.m.o.Ways == nil || x.r.Machine != "" {
		return nil
	}
	defer x.m.ring()
	for _, k := range postKinds {
		err := x.sendsKind(ctx, k.kind, x.p.Sendings(k.way))
		if x.outer.Err() != nil {
			return x.outer.Err()
		}
		if err != nil {
			x.m.warn(x.outer, "an app was not told to write to Popcan", x.w.app, err)
		}
	}
	if !x.m.lostDisk(x.outer, x.w.app) {
		return nil
	}
	return x.m.waysWanted(x.outer, x.w.app, x.p, appposts.Begun, appposts.Failed)
}

// lostDisk says that the disk of an app is away, so that what went wrong there is no fault of the app.
func (m *Manager) lostDisk(ctx context.Context, app string) bool {
	row, err := m.o.Store.Q.ServerAppGet(ctx, app)
	if err != nil || row.Seat == "" {
		return false
	}
	st, err := m.stateOf(ctx, row.Machine, app)
	return err == nil && errors.Is(hasData(st), run.ErrAway)
}

func (x *arranging) sendsKind(ctx context.Context, kind appposts.Kind, all []spec.Sending) error {
	if len(all) == 0 {
		return nil
	}
	w, err := x.m.o.Ways.Way(ctx, x.w.app, kind)
	if err != nil {
		return err
	}
	switch {
	case x.w.triesWays():
		if !triable(w.State) || !slices.ContainsFunc(all, hasTry) {
			return nil
		}
	case w.State != appposts.New && !slices.Contains(waysOpen, w.State):
		return nil
	}
	set := func(state appposts.State, why appposts.Why) error {
		return x.m.o.Ways.SetWay(x.outer, x.w.app, kind, state, why)
	}
	refused := func(err error) error { return errors.Join(err, set(appposts.Failed, appposts.WhyRefused)) }

	left := slices.DeleteFunc(slices.Clone(all), x.p.SendingTaken)
	at, err := x.pages(ctx, left)
	if err != nil {
		return refused(err)
	}
	defer at.leave()
	for i := 0; i < len(left); {
		s := left[i]
		if s.There == nil {
			i++
			continue
		}
		there, err := at.page(s.At).asks(ctx, *s.There)
		if err != nil {
			return refused(err)
		}
		if !there {
			i++
			continue
		}
		left = slices.Delete(left, i, i+1)
	}
	if len(left) == 0 {
		return set(appposts.Yours, "")
	}
	if !x.w.triesWays() {
		if err := set(appposts.Begun, ""); err != nil {
			return err
		}
	}
	if err := x.m.at(x.outer, x.w.step, "sends "+string(kind)); err != nil {
		return err
	}
	for _, s := range left {
		if s.Try != nil {
			continue
		}
		if err := x.writes(ctx, at.page(s.At), s); err != nil {
			return refused(err)
		}
	}
	if !slices.ContainsFunc(left, hasTry) {
		return set(appposts.Waiting, "")
	}
	for _, s := range left {
		if s.Try == nil {
			continue
		}
		// Some apps send a test already when they are set, so that belongs to the proof.
		came, err := x.m.o.Ways.Prove(ctx, x.w.app, kind, func(ctx context.Context) error { return x.writes(ctx, at.page(s.At), s) })
		if err != nil || !came {
			return err
		}
	}
	return nil
}

func triable(s appposts.State) bool {
	return slices.Contains([]appposts.State{appposts.Waiting, appposts.Working, appposts.Failed}, s)
}

// pages are the sessions these ask in, with the words only they know. It is nil where nothing asks the app.
func (x *arranging) pages(ctx context.Context, all []spec.Sending) (*sessions, error) {
	if !slices.ContainsFunc(all, func(s spec.Sending) bool { return len(s.Steps()) > 0 }) {
		return nil, nil
	}
	if x.p.First != spec.FirstNone && x.t.Enter == nil {
		return nil, errNoRecipe
	}
	address, err := x.m.addressOf(ctx, x.w.app)
	if err != nil {
		return nil, err
	}
	if address == "" && slices.ContainsFunc(all, namesAddress) {
		return nil, errAddress
	}
	at, err := x.sessions(ctx, address)
	if err != nil {
		return nil, err
	}
	for _, s := range at.at {
		s.words[spec.WordMessages], s.words[spec.WordOwnerMail] = spec.MessagesAt(), appposts.OwnerMail
	}
	return at, nil
}

// writes does what a page lacks to write to Popcan, and has it send a test.
func (x *arranging) writes(ctx context.Context, o *session, s spec.Sending) error {
	if len(s.Do) > 0 {
		done, err := o.asks(ctx, *s.Check)
		if err != nil {
			return err
		}
		if !done {
			did := o.run(ctx, s.Do)
			if did != nil && !errors.Is(did, run.ErrLate) && !errors.Is(did, run.ErrUnavailable) {
				return did
			}
			if done, err = o.asks(ctx, *s.Check); err == nil && !done {
				err = errUnlike
			}
			if err != nil {
				return errors.Join(did, err)
			}
		}
	}
	if s.Try == nil {
		return nil
	}
	steps := []spec.Step{*s.Try}
	if s.Check != nil {
		steps = []spec.Step{*s.Check, *s.Try}
	}
	return o.run(ctx, steps)
}

// postsOf is what the store of messages and mail asks about the apps.
type postsOf struct{ m *Manager }

func (m *Manager) Posts() appposts.Apps { return postsOf{m} }

func (p postsOf) find(ctx context.Context, app string) (record, error) {
	r, err := p.m.find(ctx, app)
	if errors.Is(err, ErrNotFound) {
		err = appposts.ErrNoApp
	}
	return r, err
}

func (p postsOf) App(ctx context.Context, app string) (appposts.App, error) {
	r, err := p.find(ctx, app)
	if err != nil {
		return appposts.App{}, err
	}
	_, pack := p.m.packOf(ctx, app)
	out := appposts.App{ID: r.ID, Title: cmp.Or(r.Title, r.ID), IconPath: p.m.iconPath(ctx, r.ID), Own: []string{}, Here: r.Machine == "", Pack: pack, Login: r.OwnerLogin}
	if r.runs == nil {
		return out, nil
	}
	if login, joined, err := p.m.LoginAt(ctx, app, appposts.Owner, "", false); err == nil && joined {
		out.Login = login
	}
	plan := r.runs.plan
	out.Pack = pack || plan.Sends()
	offer := func(all []spec.Sending) appposts.Offer {
		return appposts.Offer{Sets: len(all) > 0, Tests: slices.ContainsFunc(all, hasTry)}
	}
	out.Messages, out.Mail = offer(plan.Messages), offer(plan.Mail)
	if plan.Web == nil {
		return out, nil
	}
	add := func(address string) {
		if address = strings.TrimSuffix(address, "/"); address != "" && !slices.Contains(out.Own, address) {
			out.Own = append(out.Own, address)
		}
	}
	at, err := p.m.addressOf(ctx, app)
	if err != nil {
		return appposts.App{}, err
	}
	add(at)
	add(r.Address)
	row, err := p.m.signInRow(ctx, app)
	if err != nil {
		return appposts.App{}, err
	}
	add(row.Address)
	add(row.Seen)
	for _, x := range plan.Pages {
		add(p.m.o.Address(ctx, spec.PageKey(app, x.Service)))
	}
	return out, nil
}

// Setup makes the containers anew, now with their ways. Whatever the pack says follows by itself, as after every start.
func (p postsOf) Setup(ctx context.Context, app string) (string, error) {
	r, err := p.find(ctx, app)
	if err != nil {
		return "", err
	}
	if r.Machine != "" {
		return "", appposts.ErrElsewhere
	}
	if p.m.o.Ways == nil || r.runs == nil {
		return "", appposts.ErrNothing
	}
	_, pack := p.m.packOf(ctx, app)
	plan, to := r.runs.plan, map[appposts.Kind]appposts.State{}
	for _, k := range postKinds {
		switch {
		case len(plan.Sendings(k.way)) > 0:
			to[k.kind] = appposts.Wanted
		case !pack && !plan.Sends():
			to[k.kind] = appposts.Hand
		}
	}
	if len(to) == 0 {
		return "", appposts.ErrNothing
	}
	if err := p.m.present(ctx, r); err != nil {
		return "", ofPosts(err)
	}
	j, err := p.m.write(ctx, app, Restart, By{Key: ownersKey, Owner: true}, func(q *db.Queries, now db.ServerApp) (jobData, error) {
		if !slices.Contains([]State{Running, Starting, Failing}, State(now.State)) || now.Plan != r.Plan || now.Machine != "" {
			return jobData{}, ErrState
		}
		for kind, state := range to {
			if err := q.AppPostWayPut(ctx, db.AppPostWayPutParams{App: app, Kind: string(kind), State: string(state)}); err != nil {
				return jobData{}, err
			}
		}
		_, err := q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: 1, ID: app})
		return jobData{Plan: now.Plan, Placement: now.Placement, Wanted: true, Was: State(now.State)}, err
	})
	return j.ID, ofPosts(err)
}

func (p postsOf) Try(ctx context.Context, app string) (string, error) {
	r, err := p.find(ctx, app)
	if err != nil {
		return "", err
	}
	if r.Machine != "" {
		return "", appposts.ErrElsewhere
	}
	can := false
	for _, k := range postKinds {
		if p.m.o.Ways == nil || r.runs == nil || !slices.ContainsFunc(r.runs.plan.Sendings(k.way), hasTry) {
			continue
		}
		w, err := p.m.o.Ways.Way(ctx, app, k.kind)
		if err != nil {
			return "", err
		}
		can = can || triable(w.State)
	}
	if !can {
		return "", appposts.ErrNothing
	}
	if err := p.m.present(ctx, r); err != nil {
		return "", ofPosts(err)
	}
	j, err := p.m.orderPart(ctx, app, Arrange, By{Key: ownersKey, Owner: true}, func(_ *db.Queries, now db.ServerApp, d *jobData) error {
		if now.Plan != r.Plan || now.Machine != "" {
			return ErrState
		}
		d.Arrange = &arrangeData{Try: true}
		return nil
	}, Running)
	return j.ID, ofPosts(err)
}

func ofPosts(err error) error {
	switch {
	case errors.Is(err, ErrBusy), errors.Is(err, ErrState):
		return appposts.ErrBusy
	case errors.Is(err, run.ErrAway):
		return appposts.ErrDiskAway
	case errors.Is(err, ErrNoData):
		return appposts.ErrNoData
	}
	return err
}
