package serverapps

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// sharedPrefix begins the thing of the jobs on the shared folders of a machine.
const sharedPrefix = "shared:"

type SharedHow string

const (
	SharedBeside SharedHow = "beside"
	SharedOver   SharedHow = "over"
	// SharedFill brings only what is not there. The owner is not asked for it, since nothing changes.
	SharedFill SharedHow = "fill"
)

// ServerShared are the shared folders of one machine with their copies.
type ServerShared struct {
	Machine string `json:"machine" doc:"The id of the machine; empty is the one of the server"`
	Name    string `json:"name"`
	Gone    bool   `json:"gone" doc:"The machine is no longer one of Popcan's. Its copies can be brought to another"`
	Size    int64  `json:"size" doc:"What all shared folders there take, in bytes; 0 when that is not known"`
	Free    int64  `json:"free" doc:"What is free for copies on the server, in bytes; 0 when that is not known"`
	ServerAppCopies
	Job *ServerSharedJob `json:"job,omitempty" doc:"The last copy or restore"`
}

type ServerSharedJob struct {
	ID      string    `json:"id"`
	Kind    JobKind   `json:"kind" enum:"copy,restore"`
	Status  JobStatus `json:"status" enum:"running,done,failed"`
	Code    string    `json:"code"`
	Into    string    `json:"into" doc:"The new folder a restore beside puts the files in"`
	Started int64     `json:"started"`
	Ended   int64     `json:"ended"`
	Bytes   int64     `json:"bytes"`
	Total   int64     `json:"total"`
}

type ServerSharedPlan struct {
	Machine string `json:"machine,omitempty" maxLength:"40"`
	ServerAppCopyPlan
}

type ServerSharedAt struct {
	Machine string `json:"machine,omitempty" maxLength:"40" doc:"The id of the machine; empty is the one of the server"`
}

type ServerSharedRestore struct {
	Copy string    `json:"copy" minLength:"1" maxLength:"64"`
	From string    `json:"from,omitempty" maxLength:"40" doc:"The machine the copy is of"`
	To   string    `json:"to,omitempty" maxLength:"40" doc:"The machine it goes to"`
	How  SharedHow `json:"how" enum:"beside,over" doc:"beside puts all of it into a new folder; over puts it where it was, and a file there of the same name is replaced"`
}

type SharedService interface {
	Shared(ctx context.Context) ([]ServerShared, error)
	SetSharedPlan(ctx context.Context, in ServerSharedPlan) ([]ServerShared, error)
	CopyShared(ctx context.Context, machine string, why CopyTrigger, by By) (ServerSharedJob, error)
	DeleteShared(ctx context.Context, machine, id string) error
	RestoreShared(ctx context.Context, in ServerSharedRestore, by By) (ServerSharedJob, error)
}

// sharedSpare is what a copy of shared folders leaves free on the server, whose own database is on that disk.
const sharedSpare = 1 << 30

// SharedCopier is a Copier that knows more of the copies of shared folders.
type SharedCopier interface {
	// Shared are the names of spec.SharedOf that have copies.
	Shared(ctx context.Context) ([]string, error)
	// RoomFor is what is free where the next copy of an app is made, 0 when nobody knows.
	RoomFor(ctx context.Context, app string) int64
}

type sharedData struct {
	Copy    string      `json:"copy"`
	Trigger CopyTrigger `json:"trigger,omitempty"`
	From    string      `json:"from,omitempty"`
	How     SharedHow   `json:"how,omitempty"`
	Into    string      `json:"into,omitempty"`
}

func (m *Manager) Shared(ctx context.Context) ([]ServerShared, error) {
	if m.o.Copier == nil {
		return nil, ErrNotBuilt
	}
	all, err := m.o.Machines(ctx)
	if err != nil {
		return nil, err
	}
	out := []ServerShared{}
	for _, x := range all {
		out = append(out, ServerShared{Machine: key(x), Name: x.Name})
	}
	if len(all) == 0 {
		out = append(out, ServerShared{})
	}
	c, known := m.o.Copier.(SharedCopier)
	if known {
		names, err := c.Shared(ctx)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			at, ok := spec.SharedIn(n)
			if ok && !slices.ContainsFunc(out, func(x ServerShared) bool { return x.Machine == at }) {
				gone, err := lost(ctx, m.o.Store.Q, at)
				if err != nil {
					return nil, err
				}
				out = append(out, ServerShared{Machine: at, Gone: gone})
			}
		}
	}
	for i := range out {
		x := &out[i]
		if known {
			x.Free = c.RoomFor(ctx, spec.SharedOf(x.Machine))
		}
		m.mu.Lock()
		x.Size = m.shared[x.Machine]
		m.mu.Unlock()
		if x.ServerAppCopies, err = m.o.Copier.List(ctx, spec.SharedOf(x.Machine)); err != nil {
			return nil, err
		}
		last, err := some(m.o.Store.Q.ServerJobLast(ctx, sharedPrefix+x.Machine))
		if err != nil {
			return nil, err
		}
		if last != nil {
			j := m.sharedJob(*last)
			x.Job = &j
		}
	}
	return out, nil
}

func (m *Manager) sharedJob(j db.ServerJob) ServerSharedJob {
	d := decodeJob(j.Data)
	out := ServerSharedJob{ID: j.ID, Kind: JobKind(j.Kind), Status: JobStatus(j.Status), Code: j.Code, Started: j.StartedAt, Ended: j.EndedAt, Bytes: d.Bytes, Total: d.Total}
	if d.Shared != nil {
		out.Into = d.Shared.Into
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if f, ok := m.fetched[j.ID]; ok {
		out.Bytes, out.Total = f.Bytes, f.Total
	}
	return out
}

func (m *Manager) mayShare(ctx context.Context, machine string) error {
	if m.o.Copier == nil {
		return ErrNotBuilt
	}
	if machine == "" {
		return nil
	}
	row, err := some(m.o.Store.Q.MachineGet(ctx, machine))
	if err != nil || row == nil || row.State != joined {
		return firstOf(err, ErrNotFound)
	}
	return nil
}

func (m *Manager) SetSharedPlan(ctx context.Context, in ServerSharedPlan) ([]ServerShared, error) {
	if err := m.mayShare(ctx, in.Machine); err != nil {
		return nil, err
	}
	if err := m.o.Copier.SetPlan(ctx, spec.SharedOf(in.Machine), in.ServerAppCopyPlan); err != nil {
		return nil, err
	}
	m.ring()
	return m.Shared(ctx)
}

func (m *Manager) CopyShared(ctx context.Context, machine string, why CopyTrigger, by By) (ServerSharedJob, error) {
	return m.orderShared(ctx, machine, Copy, by, sharedData{Trigger: why, Copy: newCopyID()})
}

func (m *Manager) DeleteShared(ctx context.Context, machine, id string) error {
	if m.o.Copier == nil {
		return ErrNotBuilt
	}
	return m.o.Copier.Delete(ctx, spec.SharedOf(machine), id)
}

func (m *Manager) RestoreShared(ctx context.Context, in ServerSharedRestore, by By) (ServerSharedJob, error) {
	switch {
	case !by.Owner:
		return ServerSharedJob{}, ErrYes
	case !slices.Contains([]SharedHow{SharedBeside, SharedOver, SharedFill}, in.How):
		return ServerSharedJob{}, ErrInvalid
	}
	c, err := m.copyOf(ctx, spec.SharedOf(in.From), in.Copy)
	if err != nil {
		return ServerSharedJob{}, err
	}
	d := sharedData{Copy: c.ID, From: in.From, How: in.How, Into: "."}
	if in.How == SharedBeside {
		d.Into = "Restored " + time.Unix(c.Created, 0).In(m.zone(ctx)).Format("2006-01-02 15-04") + " " + newJobID()[len("sjob_"):][:4]
	}
	return m.orderShared(ctx, in.To, Restore, by, d)
}

// SharedBack says how the restore of a copy ended that was ordered last on a machine, empty when none was.
func (m *Manager) SharedBack(ctx context.Context, machine, copyID string) (JobStatus, error) {
	all, err := m.o.Store.Q.ServerJobsOf(ctx, sharedPrefix+machine)
	for _, j := range all {
		if d := decodeJob(j.Data).Shared; j.Kind == string(Restore) && d != nil && d.Copy == copyID {
			return JobStatus(j.Status), err
		}
	}
	return "", err
}

func (m *Manager) zone(ctx context.Context) *time.Location {
	if z, err := time.LoadLocation(m.o.Zone(ctx)); err == nil {
		return z
	}
	return time.UTC
}

func (m *Manager) orderShared(ctx context.Context, machine string, kind JobKind, by By, x sharedData) (ServerSharedJob, error) {
	if err := m.mayShare(ctx, machine); err != nil {
		return ServerSharedJob{}, err
	}
	id := newJobID()
	var row db.ServerJob
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := machines.MainBusy(ctx, q); err != nil {
			return err
		}
		last, err := some(q.ServerJobLast(ctx, sharedPrefix+machine))
		if err != nil || last != nil && last.Status == string(JobRunning) {
			return firstOf(err, ErrBusy)
		}
		if err := q.ServerJobCreate(ctx, db.ServerJobCreateParams{
			ID: id, Thing: sharedPrefix + machine, Kind: string(kind), Step: string(kind), Data: jobData{Machine: machine, Shared: &x}.encode(), Actor: by.Key, StartedAt: m.o.Now().Unix(),
		}); err != nil {
			return err
		}
		row, err = q.ServerJobGet(ctx, id)
		return err
	})
	if err != nil {
		return ServerSharedJob{}, err
	}
	m.kick()
	return m.sharedJob(row), nil
}

// beginShared goes on with a job from its start: a copy that is whole answers so, and a restore does no harm twice.
func (m *Manager) beginShared(ctx context.Context, wg *sync.WaitGroup, j db.ServerJob) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.working[j.ID] {
		return
	}
	m.working[j.ID] = true
	wg.Go(func() {
		m.doShared(ctx, j)
		m.mu.Lock()
		delete(m.working, j.ID)
		delete(m.fetched, j.ID)
		m.mu.Unlock()
		m.ring()
	})
}

func (m *Manager) doShared(ctx context.Context, j db.ServerJob) {
	d := decodeJob(j.Data)
	err := ErrInvalid
	if d.Shared != nil {
		err = m.moveShared(ctx, j, d)
	}
	if ctx.Err() != nil || err != nil && !m.o.On(ctx) {
		return
	}
	status, code := JobDone, ""
	if err != nil {
		m.warn(ctx, "a copy or a restore of shared folders failed", d.Machine, err)
		status, code = JobFailed, sharedCode(err)
	}
	m.mu.Lock()
	d.Bytes, d.Total = m.fetched[j.ID].Bytes, m.fetched[j.ID].Total
	m.mu.Unlock()
	err = m.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.ServerJobStep(ctx, db.ServerJobStepParams{Step: j.Step, Data: d.encode(), ID: j.ID}); err != nil {
			return err
		}
		_, err := q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: string(status), Code: code, EndedAt: m.o.Now().Unix(), ID: j.ID})
		return err
	})
	if err != nil {
		m.warn(ctx, "the end of a job on shared folders was not written down", d.Machine, err)
		return
	}
	if status == JobFailed {
		m.o.Tell(ctx, Notice{Kind: NoticeShared, Code: code, Job: JobKind(j.Kind)})
	}
}

func (m *Manager) moveShared(ctx context.Context, j db.ServerJob, d jobData) error {
	rt, err := m.o.Runtimes.Apps(ctx, d.Machine)
	if err != nil {
		return err
	}
	said := func(f devices.Fetched) {
		m.mu.Lock()
		m.fetched[j.ID] = f
		m.mu.Unlock()
	}
	m.clearShared(ctx, j, d.Machine)
	x := *d.Shared
	if JobKind(j.Kind) == Copy {
		if err := m.sharedFits(ctx, d.Machine, x.Copy); err != nil {
			return err
		}
		_, err := m.o.Copier.Save(ctx, rt, CopyOrder{ID: x.Copy, App: spec.SharedOf(d.Machine), Machine: d.Machine, Placement: 1, Trigger: x.Trigger, Mode: CopyCold}, said)
		return err
	}
	s, err := run.SharesOf(rt)
	if err != nil {
		return ErrNotBuilt
	}
	c, err := run.CopiesOf(rt)
	if err != nil {
		return ErrNotBuilt
	}
	from := spec.SharedOf(x.From)
	err = m.o.Copier.Bring(ctx, rt, from, 1, j.ID, x.Copy, said)
	if err == nil {
		err = s.Settle(ctx, from, j.ID, run.Settling{Into: x.Into, Over: x.How == SharedOver})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if left := c.DropBeside(ctx, from, 1, j.ID); left != nil {
		m.warn(ctx, "what was left of a copy of shared folders stays", d.Machine, left)
	}
	return err
}

// sharedFits refuses a copy that would fill the disk of the server: what is there beyond the newest copy has to fit.
func (m *Manager) sharedFits(ctx context.Context, machine, id string) error {
	c, ok := m.o.Copier.(SharedCopier)
	if !ok {
		return nil
	}
	m.mu.Lock()
	need := m.shared[machine]
	m.mu.Unlock()
	st, err := m.o.Copier.List(ctx, spec.SharedOf(machine))
	if err != nil {
		return err
	}
	done := func(x ServerAppCopy) bool { return x.Status == "done" }
	if slices.ContainsFunc(st.Copies, func(x ServerAppCopy) bool { return x.ID == id && done(x) }) {
		return nil
	}
	if i := slices.IndexFunc(st.Copies, done); i >= 0 {
		need -= st.Copies[i].Size
	}
	if free := c.RoomFor(ctx, spec.SharedOf(machine)); need > 0 && free > 0 && need > free-sharedSpare {
		return run.ErrDisk
	}
	return nil
}

// clearShared drops what a restore left beside when its machine went away before the end.
func (m *Manager) clearShared(ctx context.Context, now db.ServerJob, machine string) {
	all, err := m.o.Store.Q.ServerJobsOf(ctx, now.Thing)
	if err != nil {
		m.warn(ctx, "the jobs on shared folders were not read", machine, err)
		return
	}
	for _, j := range all {
		d := decodeJob(j.Data).Shared
		m.mu.Lock()
		cleared := m.cleared[j.ID]
		m.mu.Unlock()
		if cleared || j.ID == now.ID || j.Kind != string(Restore) || j.Status != string(JobFailed) || d == nil {
			continue
		}
		if err := m.dropBeside(ctx, machine, spec.SharedOf(d.From), 1, j.ID); err != nil {
			m.warn(ctx, "what was left of a copy of shared folders stays", machine, err)
		}
	}
}

func sharedCode(err error) string {
	switch {
	case errors.Is(err, run.ErrDisk):
		return CodeDisk
	case errors.Is(err, run.ErrHost):
		return CodeHost
	case errors.Is(err, run.ErrRefused):
		return CodeRefuses
	case errors.Is(err, run.ErrUnavailable), errors.Is(err, ErrUnavailable):
		return CodeAway
	case errors.Is(err, ErrNotBuilt):
		return CodeNotBuilt
	}
	return CodeCopy
}
