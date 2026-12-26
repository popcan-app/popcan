package machinetest

import (
	"context"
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
}

var _ machines.PhoneMover = (*Mover)(nil)

func NewMover() *Mover { return &Mover{at: MainID} }

func (m *Mover) State(context.Context) (machines.PhoneMoveState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := machines.PhoneMoveState{Targets: []machines.PhoneTarget{{Machine: m.at, Here: true, Problems: []machines.Problem{}}}}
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
	if machine == m.at || m.job != nil && m.job.Status == "running" {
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
