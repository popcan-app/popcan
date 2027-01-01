package serverapps

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// CodeLost is an app whose machine was removed without asking it.
	CodeLost = "lost"
	// CodeElsewhere is a plan that wants something of an app on another machine.
	CodeElsewhere = "elsewhere"

	joined = "joined"
)

var (
	// ErrFit: something speaks against the machine that was chosen.
	ErrFit = errors.New("serverapps: the app cannot run on that machine")
	// ErrLost: the machine does not belong to this Popcan any more, and nothing on it can be reached again.
	ErrLost = errors.New("serverapps: the machine of the app is gone")

	errElsewhere = errors.New("serverapps: the plan wants something of an app on another machine")
)

// ServerAppPlace is a machine an app can be put on.
type ServerAppPlace struct {
	Machine  string             `json:"machine"`
	Name     string             `json:"name" doc:"The owner's word for it"`
	Main     bool               `json:"main" doc:"Popcan runs on this one"`
	Room     ServerAppRoom      `json:"room"`
	Problems []machines.Problem `json:"problems" doc:"What speaks against the app there"`
}

func (m *Manager) machines(ctx context.Context) []machines.AppMachine {
	list, err := m.o.Machines(ctx)
	if err != nil {
		m.warn(ctx, "the machines for server apps are not known", "", err)
		return nil
	}
	return list
}

// awaited is the list for an order to one of them, which may have joined a moment ago.
func (m *Manager) awaited(ctx context.Context, id string) ([]machines.AppMachine, error) {
	list := m.machines(ctx)
	if !slices.ContainsFunc(list, func(x machines.AppMachine) bool { return x.ID == id && x.Starting }) {
		return list, nil
	}
	if err := m.o.Ready(ctx, id); err != nil {
		return nil, err
	}
	return m.machines(ctx), nil
}

// key is how the row of an app names a machine.
func key(m machines.AppMachine) string {
	if m.Main {
		return ""
	}
	return m.ID
}

// places are the machines a new app can go to, none while there is only one. An app that has data stays with it.
func (m *Manager) places(ctx context.Context, r record, p spec.Plan) ([]ServerAppPlace, error) {
	out := []ServerAppPlace{}
	if free, err := m.free(ctx, m.o.Store.Q, r.ServerApp); err != nil || !free {
		return out, err
	}
	list := m.machines(ctx)
	if len(list) < 2 {
		return out, nil
	}
	for _, x := range list {
		at, err := m.placeOf(ctx, p, x)
		if err != nil {
			return nil, err
		}
		out = append(out, at)
	}
	return out, nil
}

func (m *Manager) placeOf(ctx context.Context, p spec.Plan, x machines.AppMachine) (ServerAppPlace, error) {
	at := ServerAppPlace{Machine: x.ID, Name: x.Name, Main: x.Main, Room: m.room(ctx, p.App, key(x))}
	at.Problems = machines.FitApp(x, p.Memory(), at.Room.Memory, at.Room.Disk)
	far, err := m.elsewhere(ctx, m.o.Store.Q, p, key(x))
	at.Problems = append(at.Problems, far...)
	return at, err
}

// free says that nothing of the app is on any machine: it never ran, or its machine or its disk is gone for good.
func (m *Manager) free(ctx context.Context, q *db.Queries, app db.ServerApp) (bool, error) {
	switch State(app.State) {
	case "", Draft:
		return true, nil
	case Removed:
		if gone, err := lost(ctx, q, app.Machine); err != nil || gone {
			return gone, err
		}
		return forgotten(ctx, q, app.Seat)
	}
	return false, nil
}

func lost(ctx context.Context, q *db.Queries, machine string) (bool, error) {
	if machine == "" {
		return false, nil
	}
	_, err := q.MachineGet(ctx, machine)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return false, err
}

// elsewhere is what a plan would share with apps of other machines, and what they want of it. Shared folders and
// connections are only between apps of one machine.
func (m *Manager) elsewhere(ctx context.Context, q *db.Queries, p spec.Plan, machine string) ([]machines.Problem, error) {
	out := []machines.Problem{}
	rows, err := q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	note := func(code machines.ProblemCode, subject string) {
		if x := (machines.Problem{Code: code, Hard: true, Subject: subject}); !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	if machine != "" && len(p.Ways()) > 0 {
		note(machines.ProblemStorage, "")
	}
	for _, row := range rows {
		if s := State(row.State); row.ID == p.App || row.Machine == machine || s == Draft || s == Removed {
			continue
		}
		if gone, err := lost(ctx, q, row.Machine); err != nil || gone {
			if err != nil {
				return nil, err
			}
			continue
		}
		r, err := recordOf(ctx, q, row)
		if err != nil {
			return nil, err
		}
		plans := []spec.Plan{r.shown()}
		if r.newest != nil && r.newest.ApprovedAt > 0 && r.newest.Hash != row.Plan {
			plans = append(plans, r.newest.plan)
		}
		for _, other := range plans {
			if name, ok := sharing(p, other); ok {
				note(machines.ProblemShared, name)
			}
			if connects(p, other.App) || connects(other, p.App) {
				note(machines.ProblemConnected, row.ID)
			}
		}
	}
	return out, nil
}

func connects(p spec.Plan, app string) bool {
	return slices.ContainsFunc(p.Connect, func(c spec.Connection) bool { return c.App == app })
}

// sharing is a shared folder of a that b sees too.
func sharing(a, b spec.Plan) (string, bool) {
	within := func(x, y string) bool { return y == "." || x == y || strings.HasPrefix(x, y+"/") }
	for _, x := range a.Folders {
		for _, y := range b.Folders {
			if x.Kind == spec.Shared && y.Kind == spec.Shared && (within(x.Name, y.Name) || within(y.Name, x.Name)) {
				return x.Name, true
			}
		}
	}
	return "", false
}

// settleAt is the machine an app that is installed goes to, as its row names it. It is part of the step that writes the job down.
func (m *Manager) settleAt(ctx context.Context, q *db.Queries, now db.ServerApp, chosen *machines.AppMachine) (string, error) {
	free, err := m.free(ctx, q, now)
	if err != nil {
		return "", err
	}
	to := now.Machine
	switch {
	case chosen != nil:
		to = key(*chosen)
	case free:
		to = ""
	}
	if to != now.Machine && !free {
		return "", ErrState
	}
	if to != "" {
		row, err := q.MachineGet(ctx, to)
		if errors.Is(err, sql.ErrNoRows) || err == nil && row.State != joined {
			return "", ErrFit
		}
		if err != nil {
			return "", err
		}
	}
	if to != now.Machine {
		_, err = q.ServerAppMachineSet(ctx, db.ServerAppMachineSetParams{Machine: to, ID: now.ID})
	}
	return to, err
}

// chosen is the machine the owner named, nil when none was.
func (m *Manager) chosen(ctx context.Context, r record, p spec.Plan, id string) (*machines.AppMachine, error) {
	if id == "" {
		return nil, nil
	}
	list, err := m.awaited(ctx, id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(x machines.AppMachine) bool { return x.ID == id })
	if i < 0 {
		return nil, ErrFit
	}
	if x := list[i]; !x.Main {
		room := m.room(ctx, r.ID, x.ID)
		if len(machines.FitApp(x, p.Memory(), room.Memory, room.Disk)) > 0 {
			return nil, ErrFit
		}
	}
	return &list[i], nil
}

// Uses says which apps are on a machine, for whoever wants to remove it. A removed app counts while its data is there.
func (m *Manager) Uses(ctx context.Context, machine string) ([]machines.Use, error) {
	if self, err := some(m.o.Store.Q.MachineSelf(ctx)); err != nil {
		return nil, err
	} else if self != nil && self.Machine == machine {
		machine = ""
	}
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	out := []machines.Use{}
	for _, r := range rows {
		if r.Machine == machine && State(r.State) != Draft {
			out = append(out, machines.Use{Kind: machines.UseApp, ID: r.ID, Title: r.Title})
		}
	}
	away, err := m.awayAt(ctx, machine)
	for _, r := range away {
		out = append(out, machines.Use{Kind: machines.UseApp, ID: r.App, Title: r.Title})
	}
	return out, err
}

// markLost leaves out an app that is not as it was when r was read: it may be removed by now.
func (m *Manager) markLost(ctx context.Context, r db.ServerApp) error {
	lost := false
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		row, err := some(q.ServerAppGet(ctx, r.ID))
		if err != nil || row == nil || row.Code == CodeLost || row.State != r.State || row.Machine != r.Machine || row.Placement != r.Placement {
			return err
		}
		last, err := some(q.ServerJobLast(ctx, thingPrefix+r.ID))
		if err != nil || last != nil && last.Status == string(JobRunning) {
			return err
		}
		lost = true
		_, err = q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(Failing), Code: CodeLost, Now: m.o.Now().Unix(), ID: r.ID})
		return err
	})
	if err != nil || !lost {
		return err
	}
	m.ring()
	m.o.Tell(ctx, Notice{App: r.ID, Title: r.Title, Kind: NoticeTrouble, Code: CodeLost})
	return nil
}
