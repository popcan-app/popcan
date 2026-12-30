package serverapps

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// facts are what Popcan itself knows of an app that is or was here.
func (m *Manager) facts(ctx context.Context, r record) ([]ServerAppFact, error) {
	if r.runs == nil || State(r.State) == Removed {
		return []ServerAppFact{}, nil
	}
	p := r.runs.plan
	state, _ := m.now(r)
	state, code := r.told(state, r.Code)
	runs := ServerAppFact{FactRuns, FactUnknown, string(state)}
	switch state {
	case Running:
		runs = ServerAppFact{FactRuns, FactWorks, code}
	case Failing:
		runs = ServerAppFact{FactRuns, FactFails, code}
	case Stopped:
		runs.State = FactFails
	}
	out := []ServerAppFact{runs}
	if p.Web != nil {
		out = append(out, m.pageFacts(ctx, r, *p.Web)...)
	}
	copies, err := m.copyFacts(ctx, r)
	return append(out, copies...), err
}

func (m *Manager) pageFacts(ctx context.Context, r record, w spec.Web) []ServerAppFact {
	at := m.o.Address(ctx, r.ID)
	door, secure := ServerAppFact{FactDoor, FactWorks, ""}, ServerAppFact{FactSecure, FactOff, "home"}
	u, err := url.Parse(at)
	host := ""
	if err == nil {
		host = u.Hostname()
	}
	switch {
	case w.SignIn == spec.SignInApp:
		door.State, door.Why = FactFails, "own-sign-in"
	case at == "":
		door.State, door.Why = FactUnknown, CodeAddress
	case len(w.Open) > 0:
		door.Why = "open-paths"
	}
	switch {
	case err == nil && u.Scheme == "https", host == "localhost", strings.HasSuffix(host, ".localhost"):
		secure.State, secure.Why = FactWorks, ""
	case w.Secure:
		secure.State = FactFails
	}
	owned, signIn, frame := ServerAppFact{FactOwned, FactUnknown, ""}, ServerAppFact{FactSignIn, FactUnknown, ""}, ServerAppFact{FactFrame, FactUnknown, ""}
	k, err := m.owners(ctx, r.ID, r.runs.plan)
	refused := r.CardRefusedAt > 0 && k.secret != ownersSecret
	switch {
	case knownOf(r.ServerApp, r.runs.plan) != nil:
		owned.State, owned.Why = FactFails, "known"
	case err == nil && refused:
		owned.State, owned.Why = FactFails, "refused"
	case err == nil:
		owned.State = FactWorks
	case errors.Is(err, ErrNoSignIn) && r.runs.plan.First == spec.FirstSignup && r.OwnedAt == 0:
		owned.State, owned.Why = FactFails, "nobody"
	}
	if from := m.shelfOf(ctx, r.ID, r.runs.Tree); from != nil {
		e := m.o.Shelf.Test(from.app.Name).Enter
		switch {
		case e == nil:
			signIn.State, signIn.Why = FactOff, "by-hand"
			frame.State = FactOff
		case refused:
			signIn.State, signIn.Why = FactFails, "refused"
		default:
			signIn.State, signIn.Why = FactWorks, "checked"
		}
		if e != nil && e.Frame {
			frame.State = FactWorks
		}
		return []ServerAppFact{door, secure, owned, signIn, frame}
	}
	if row, err := some(m.o.Store.Q.ServerAppRecipeGet(ctx, r.ID)); err == nil && row != nil {
		signIn.State = FactWorks
		switch {
		case row.Page != webPage(w):
			signIn.State, signIn.Why = FactUnknown, "another-page"
		case refused:
			signIn.State, signIn.Why = FactFails, "refused"
		case row.Frame != "":
			frame.State = map[string]FactState{string(FactLikely): FactLikely, "no": FactFails}[row.Frame]
		}
	}
	return []ServerAppFact{door, secure, owned, signIn, frame}
}

func (m *Manager) copyFacts(ctx context.Context, r record) ([]ServerAppFact, error) {
	made, tried := ServerAppFact{FactCopy, FactUnknown, ""}, ServerAppFact{FactTrial, FactUnknown, ""}
	if len(r.runs.plan.Folders) == 0 {
		made.State, tried.State = FactOff, FactOff
		return []ServerAppFact{made, tried}, nil
	}
	if m.o.Copier == nil {
		return []ServerAppFact{made, tried}, nil
	}
	all, err := m.o.Copier.List(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all.Copies, func(c ServerAppCopy) bool { return c.Status == "done" })
	switch {
	case i >= 0 && all.Copies[i].Unread > 0:
		made.State, made.Why = FactFails, "unread"
	case i >= 0:
		made.State = FactWorks
	case all.Problem != "":
		made.State, made.Why = FactFails, all.Problem
	}
	switch m.trialOf(ctx, r.ID) {
	case TrialWorks:
		tried.State = FactWorks
	case TrialFails:
		tried.State = FactFails
	case TrialRunning:
		tried.Why = string(TrialRunning)
	}
	return []ServerAppFact{made, tried}, nil
}

func (m *Manager) trialOf(ctx context.Context, app string) CopyTrial {
	t, ok := m.o.Copier.(Trier)
	if !ok {
		return TrialNone
	}
	m.mu.Lock()
	running := m.trials[app] != nil
	m.mu.Unlock()
	if running {
		return TrialRunning
	}
	return t.LastTrial(ctx, app)
}

func (m *Manager) SetupCopy(ctx context.Context, app string, try bool, by By) (ServerAppCopyLook, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppCopyLook{}, err
	}
	if r.runs == nil || State(r.State) == Removed {
		return ServerAppCopyLook{}, ErrState
	}
	if m.o.Copier == nil {
		return ServerAppCopyLook{}, ErrNotBuilt
	}
	p := r.runs.plan
	st, err := m.stateOf(ctx, r.Machine, app)
	if err == nil && st != nil {
		p = p.Keeping(st.Kept)
	}
	out := ServerAppCopyLook{Folders: []string{}, Databases: []string{}, Outside: []string{}, Trial: m.trialOf(ctx, app)}
	add := func(to *[]string, s string) {
		if !slices.Contains(*to, s) {
			*to = append(*to, s)
		}
	}
	for _, s := range p.Services {
		for _, x := range s.Mounts {
			switch x.Kind {
			case spec.FromOwn:
				add(&out.Folders, s.Name+":"+x.Target)
			case spec.FromShared:
				add(&out.Outside, x.Name)
			}
		}
	}
	named, looked := databases(p)
	for _, d := range named {
		add(&out.Databases, d.Service+" ("+d.Kind+")")
	}
	out.Stands = len(p.Copies.Stop) > 0 || slices.ContainsFunc(p.Services, isClosed) || len(named) == 0 && len(looked) == 0 && ownFolders(p)
	all, err := m.o.Copier.List(ctx, app)
	if err != nil {
		return out, err
	}
	if i := slices.IndexFunc(all.Copies, func(c ServerAppCopy) bool { return c.Status == "done" }); i >= 0 {
		out.Last = all.Copies[i].Created
	}
	_, trier := m.o.Copier.(Trier)
	free := m.o.Room(ctx, r.Machine).Disk
	if st == nil || !trier || st.Disk > maxTrialCopy || free > 0 && free < trialRoom*st.Disk {
		if out.Trial == TrialNone {
			out.Trial = TrialBig
		}
		try = false
	}
	if !try {
		return out, nil
	}
	if err := m.presentNow(ctx, app); err != nil {
		return out, err
	}
	j, err := m.orderPart(ctx, app, Copy, by, func(_ *db.Queries, _ db.ServerApp, d *jobData) error {
		d.Copy = &copyData{Trigger: CopyByHand, Setup: true}
		return nil
	}, Running, Starting, Failing, Stopped)
	if err != nil {
		return out, err
	}
	out.Trial, out.Job = TrialRunning, &j
	return out, nil
}
