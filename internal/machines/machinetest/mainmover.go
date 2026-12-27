package machinetest

import (
	"context"
	"slices"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// MainMover is a machines.MainMover that moves nothing: Reach and End say how far the move is.
type MainMover struct {
	mu     sync.Mutex
	n      int
	at     string
	job    *machines.MainMove
	before *machines.MainBefore
}

// MainTaker is a machines.MainTaker. Find puts something there to take over.
type MainTaker struct {
	mu    sync.Mutex
	state machines.MainTaking
}

var (
	_ machines.MainMover = (*MainMover)(nil)
	_ machines.MainTaker = (*MainTaker)(nil)
)

func NewMainMover() *MainMover { return &MainMover{at: MainID} }

func (m *MainMover) State(context.Context) (machines.MainMoveState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := machines.MainMoveState{
		Targets: []machines.MainTarget{{Machine: "m_attic", Name: "Attic", Problems: []machines.Problem{}, Bytes: 2 << 30, Seconds: 180, Pause: 40, Panel: "https://attic.example.com"}},
		Changes: []machines.MainChange{{Thing: machines.ThingAddress, Fate: "again"}, {Thing: machines.ThingPasskeys, Fate: "again"}, {Thing: machines.ThingGit, Fate: "goes"}, {Thing: machines.ThingBackups, Fate: "stays"}},
	}
	if m.job != nil {
		j := *m.job
		out.Job = &j
	}
	if m.before != nil {
		b := *m.before
		out.Before = &b
	}
	return out, nil
}

func (m *MainMover) Move(_ context.Context, machine string, keep bool) (machines.MainMove, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.move(machine, keep)
}

func (m *MainMover) move(machine string, keep bool) (machines.MainMove, error) {
	if m.job != nil && m.job.Status == "running" {
		return machines.MainMove{}, machines.ErrMainMoves
	}
	if machine == m.at {
		return machines.MainMove{}, machines.ErrMain
	}
	m.n++
	m.job = &machines.MainMove{ID: "sjob_" + strconv.Itoa(m.n), Step: machines.MainChecks, Steps: slices.Clone(machines.MainMoveSteps), Status: "running", From: m.at, To: machine, Keep: keep, Started: at}
	return *m.job, nil
}

func (m *MainMover) Stop(context.Context) (machines.MainMove, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil || m.job.Status != "running" || slices.Index(m.job.Steps, m.job.Step) >= slices.Index(m.job.Steps, machines.MainSwitches) {
		return machines.MainMove{}, machines.ErrNoWay
	}
	m.job.Stopping = true
	return *m.job, nil
}

func (m *MainMover) Back(context.Context) (machines.MainMove, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.before == nil || !m.before.Back {
		return machines.MainMove{}, machines.ErrNoWay
	}
	return m.move(m.before.Machine, true)
}

func (m *MainMover) Clear(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.before == nil || !m.before.Keeps {
		return machines.ErrNoWay
	}
	m.before.Keeps, m.before.Back, m.before.ClearAt = false, false, 0
	return nil
}

func (m *MainMover) Reach(step machines.MainStep) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil {
		m.job.Step = step
	}
}

// End ends the move that runs. After one that is done the server before is there to go back to.
func (m *MainMover) End(status, code string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil {
		return
	}
	m.job.Status, m.job.Code, m.job.Ended = status, code, at+1
	if status == "done" {
		m.before = &machines.MainBefore{Machine: m.job.From, Name: "Before", Way: "move", Since: at, Back: true, Keeps: m.job.Keep, ClearAt: at + 7*24*3600, Heard: true}
		m.at = m.job.To
	}
}

func NewMainTaker() *MainTaker {
	return &MainTaker{state: machines.MainTaking{State: "none", Machines: []machines.MainFound{}, Things: []machines.MainFinding{}, Lost: []string{}, Stores: []machines.MainStore{}}}
}

func (t *MainTaker) Find(m machines.MainFound, things ...machines.MainFinding) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state.State == "none" {
		t.state.State, t.state.Machine, t.state.Name, t.state.BackupAt = "asks", MainID, "Server 1", at
		t.state.Command = "sudo popcan-address https://panel.example.com"
	}
	t.state.Machines, t.state.Things = append(t.state.Machines, m), append(t.state.Things, things...)
}

func (t *MainTaker) now() machines.MainTaking {
	s := t.state
	s.Machines, s.Things = slices.Clone(s.Machines), slices.Clone(s.Things)
	return s
}

func (t *MainTaker) Taking(context.Context) (machines.MainTaking, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.now(), nil
}

func (t *MainTaker) TakeOver(_ context.Context, off, again bool) (machines.MainTaking, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.state.State != "asks":
		return machines.MainTaking{}, machines.ErrNoWay
	case !off:
		return machines.MainTaking{}, machines.ErrWord
	case !again && slices.ContainsFunc(t.state.Machines, func(m machines.MainFound) bool { return m.Code == "term" }):
		return machines.MainTaking{}, machines.ErrLater
	}
	t.state.State = "taken"
	for i := range t.state.Machines {
		if t.state.Machines[i].State == "here" {
			t.state.Machines[i].State = "taken"
		} else {
			t.state.State = "takes"
		}
	}
	return t.now(), nil
}

func (t *MainTaker) GoWithout(context.Context) (machines.MainTaking, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state.State != "asks" {
		return machines.MainTaking{}, machines.ErrNoWay
	}
	t.state.State = "left"
	return t.now(), nil
}

func (t *MainTaker) AnswerFinding(_ context.Context, machine, kind, id string, take bool) (machines.MainTaking, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state.State != "takes" && t.state.State != "taken" {
		return machines.MainTaking{}, machines.ErrTaking
	}
	for i, x := range t.state.Things {
		if x.Machine == machine && x.Kind == kind && x.ID == id {
			t.state.Things[i].Answer = "leave"
			if take {
				t.state.Things[i].Answer = "take"
			}
			return t.now(), nil
		}
	}
	return machines.MainTaking{}, machines.ErrNotFound
}

func (t *MainTaker) BringApps(context.Context) (machines.MainTaking, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state.State == "none" || t.state.State == "asks" {
		return machines.MainTaking{}, machines.ErrTaking
	}
	for i, x := range t.state.Things {
		if x.Kind == "app" && x.Fate == "missing" && x.Answer != "leave" {
			t.state.Things[i].Answer, t.state.Things[i].Back = "take", "waits"
		}
	}
	return t.now(), nil
}

func (t *MainTaker) FoundApp(_ context.Context, machine, id string) (machines.MainFoundApp, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !slices.ContainsFunc(t.state.Things, func(x machines.MainFinding) bool { return x.Machine == machine && x.ID == id && x.Kind == "app" }) {
		return machines.MainFoundApp{}, machines.ErrNotFound
	}
	return machines.MainFoundApp{Title: id, Images: []string{"docker.io/example/" + id + ":1"}, Wishes: []spec.Wish{{Code: spec.OutsideOpen}}}, nil
}
