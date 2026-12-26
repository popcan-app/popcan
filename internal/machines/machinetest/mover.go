package machinetest

import (
	"context"
	"io"
	"slices"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/machines"
)

// Mover is a machines.PhoneMover that moves nothing: End says how the move ended.
type Mover struct {
	mu   sync.Mutex
	n    int
	at   string
	job  *machines.PhoneMove
	back *machines.PhoneBack
	// asks is a move that waits for the owner's word.
	asks   bool
	others []machines.PhoneOther
}

var _ machines.PhoneMover = (*Mover)(nil)

func NewMover() *Mover { return &Mover{at: MainID} }

func (m *Mover) State(context.Context) (machines.PhoneMoveState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := machines.PhoneMoveState{Targets: []machines.PhoneTarget{{Machine: m.at, Here: true, Problems: []machines.Problem{}}}, Others: slices.Clone(m.others)}
	if out.Others == nil {
		out.Others = []machines.PhoneOther{}
	}
	if m.job != nil {
		j := *m.job
		out.Job = &j
	}
	if m.back != nil {
		b := *m.back
		out.Back = &b
	}
	return out, nil
}

func (m *Mover) Move(_ context.Context, machine string) (machines.PhoneMove, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil && m.job.Status == "running" {
		return machines.PhoneMove{}, machines.ErrMoving
	}
	if machine == m.at {
		return machines.PhoneMove{}, machines.ErrState
	}
	m.n++
	m.job = &machines.PhoneMove{
		ID: "sjob_" + strconv.Itoa(m.n), Kind: machines.PhoneMoves, Step: machines.StepCheck, Steps: slices.Clone(machines.PhoneMoveSteps[machines.PhoneMoves]),
		Status: "running", From: m.at, To: machine, Started: at,
	}
	return *m.job, nil
}

func (m *Mover) Back(ctx context.Context) (machines.PhoneMove, error) {
	m.mu.Lock()
	to := m.back
	m.mu.Unlock()
	if to == nil {
		return machines.PhoneMove{}, machines.ErrNoWay
	}
	return m.Move(ctx, to.Machine)
}

func (m *Mover) Take(ctx context.Context, machine string) (machines.PhoneMove, error) {
	m.mu.Lock()
	lies := slices.ContainsFunc(m.others, func(o machines.PhoneOther) bool { return o.Machine == machine && o.Same && !o.Known })
	m.mu.Unlock()
	if !lies {
		return machines.PhoneMove{}, machines.ErrNoWay
	}
	j, err := m.Move(ctx, machine)
	if err != nil {
		return j, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.job.Kind, m.job.Steps = machines.PhoneTakes, slices.Clone(machines.PhoneMoveSteps[machines.PhoneTakes])
	return *m.job, nil
}

func (m *Mover) Stop(context.Context) (machines.PhoneMove, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil || m.job.Status != "running" {
		return machines.PhoneMove{}, machines.ErrNoWay
	}
	m.job.Stopping = true
	return *m.job, nil
}

// End ends the move that runs. One that is done leaves a way back.
func (m *Mover) End(status, code string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil {
		return
	}
	m.job.Status, m.job.Code, m.job.Ended = status, code, at+1
	if status == "done" {
		m.back = &machines.PhoneBack{Machine: m.job.From, Since: at, Until: at + 7*24*3600}
		m.at = m.job.To
	}
}

// Ask makes the move that runs wait for the word that the other machine is off.
func (m *Mover) Ask() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil {
		m.asks, m.job.Code = true, "off"
	}
}

func (m *Mover) Off(context.Context) (machines.PhoneMove, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil || !m.asks {
		return machines.PhoneMove{}, machines.ErrNoWay
	}
	m.asks, m.job.Code = false, ""
	return *m.job, nil
}

// Lie puts a phone on a machine this server does not have it on.
func (m *Mover) Lie(o machines.PhoneOther) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.others = append(m.others, o)
}

func (m *Mover) Discard(_ context.Context, machine string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.others)
	m.others = slices.DeleteFunc(m.others, func(o machines.PhoneOther) bool { return o.Machine == machine })
	if len(m.others) == n {
		return machines.ErrNotFound
	}
	return nil
}

// Apps has one app of each kind.
func (m *Mover) Apps(context.Context, string) ([]machines.PhoneApp, error) {
	return []machines.PhoneApp{
		{Package: "org.example.notes", ABIs: []string{}, Fate: machines.AppRuns},
		{Package: "org.example.player", Name: "3.7.2", ABIs: []string{"x86_64"}, Fate: machines.AppStore},
		{Package: "org.example.game", ABIs: []string{"x86_64"}, Fate: machines.AppOff},
	}, nil
}

func (m *Mover) File(_ context.Context, _, pkg string, size int64, body io.Reader) error {
	n, err := io.Copy(io.Discard, body)
	if err != nil {
		return err
	}
	if n != size || pkg != "org.example.game" {
		return machines.ErrFile
	}
	return nil
}
