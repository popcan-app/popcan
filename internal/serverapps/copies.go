package serverapps

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ErrCopy: a copy could not be made, read or put back.
var ErrCopy = errors.New("serverapps: the copy could not be used")

// ErrPlaceAway: no place the copy may go to can be reached.
var ErrPlaceAway = errors.New("serverapps: no place for the copy can be reached")

// ErrThere: an app that should come back from another server is on this one already.
var ErrThere = errors.New("serverapps: the app is there already")

// ErrNoPlace: no place of the backups takes a copy, so nothing is put away.
var ErrNoPlace = errors.New("serverapps: no place of the backups takes a copy")

type CopyTrigger string

const (
	CopyByHand        CopyTrigger = "manual"
	CopyPlanned       CopyTrigger = "schedule"
	CopyBeforeUpdate  CopyTrigger = "before-update"
	CopyBeforeRestore CopyTrigger = "before-restore"
)

// CopyMode is how the data of the app is read.
type CopyMode string

const (
	// CopyLive dumps the databases and reads the rest while the app runs.
	CopyLive CopyMode = "live"
	// CopyWarm reads everything while the app runs, only so that the cold one after it is short. It is no copy by itself.
	CopyWarm CopyMode = "warm"
	// CopyCold reads an app that does not run.
	CopyCold CopyMode = "cold"
)

type ServerAppCopy struct {
	ID       string            `json:"id"`
	Created  int64             `json:"created"`
	Trigger  CopyTrigger       `json:"trigger" enum:"manual,schedule,before-update,before-restore"`
	Status   string            `json:"status" enum:"running,done,failed"`
	Error    string            `json:"error,omitempty"`
	Size     int64             `json:"size"`
	Unread   int               `json:"unread,omitempty" doc:"Files that could not be read and are missing in it"`
	Plan     string            `json:"plan" doc:"The hash of the plan that ran then; the copy goes back with it"`
	Images   []string          `json:"images" doc:"What that plan runs, as name:tag"`
	Places   []string          `json:"places" doc:"The places of the backups that have it"`
	Waiting  []string          `json:"waiting" doc:"The places it still has to come to; until then it is lost with those that have it"`
	Until    int64             `json:"until" doc:"When it is deleted by itself; 0 for one that the plan keeps"`
	Switches []ServerAppSwitch `json:"switches,omitempty" doc:"What it would switch on and off, against now; absent when nothing"`
	// Tree names the files the plan was made from.
	Tree string `json:"-"`
}

type ServerAppCopyPlan struct {
	Preset string   `json:"preset" enum:"light,full,off" doc:"light keeps fewer copies than full, as with the other backups"`
	Places []string `json:"places" maxItems:"10" doc:"The places of the backups; empty is all that Popcan itself uses"`
}

type ServerAppCopies struct {
	Copies []ServerAppCopy     `json:"copies" doc:"The newest first"`
	Plan   ServerAppCopyPlan   `json:"plan"`
	First  string              `json:"first,omitempty" enum:"now,phone,key" doc:"When the first copy comes by itself; absent when there is one or none is planned. now: about ten minutes after the installation. phone: once the phone is ready. key: once the owner says that the backup key is saved or adds a place, and otherwise at the hour of the other backups"`
	Files  *ServerAppKeptFiles `json:"files,omitempty" doc:"The files the app keeps in buckets; absent when there are none"`
	// Problem is there when no copy can be made now.
	Problem string `json:"problem,omitempty" enum:"off,place,room,machine" doc:"Why no copy can be made now: backups are off, no place takes them, the disk is full, or the machine of the app cannot"`
}

type ServerAppRestore struct {
	Copy string `json:"copy" minLength:"1" maxLength:"64" doc:"The id of the copy"`
	// Keep is a copy of now, made first.
	Keep  bool `json:"keep,omitempty" doc:"Make a copy of what is there now first"`
	Files bool `json:"files,omitempty" doc:"Put the files the app has in buckets on servers of the owner back too, as they were at the time of that copy. Those whose files are gone always come back"`
	// Machine is for an app that is nowhere.
	Machine string `json:"machine,omitempty" maxLength:"40" doc:"The id of the machine for an app that was removed or whose machine is gone; empty is the machine of the server"`
}

// CopyService is the part of Service for copies. The file copies.go has all of it.
type CopyService interface {
	Copies(ctx context.Context, app string) (ServerAppCopies, error)
	SetCopyPlan(ctx context.Context, app string, in ServerAppCopyPlan) (ServerAppCopies, error)
	Copy(ctx context.Context, app string, by By) (ServerJob, error)
	DeleteCopy(ctx context.Context, app, id string) error
	Restore(ctx context.Context, app string, in ServerAppRestore, by By) (ServerJob, error)
	// BringAll orders every app without its data back from its newest copy.
	BringAll(ctx context.Context) ([]ServerApp, error)
}

// CopyOrder is one copy to make. The same ID again goes on with it or answers the one that is there.
type CopyOrder struct {
	ID        string
	App       string
	Machine   string
	Placement int64
	Plan      string
	Images    []string
	Tree      string
	Trigger   CopyTrigger
	Mode      CopyMode
	// Days is how long it stays, 0 when the plan decides.
	Days int
	// Whole refuses a copy with files that could not be read.
	Whole bool
	// Begins is called when no other backup is in the way any more, right before the app is read. Its error ends the copy.
	Begins func(ctx context.Context) error
}

// Copier keeps the copies of apps with the other backups. The rows are those of the backups with the thing app:<id>.
type Copier interface {
	// Save is over when the copy is in one place at the least. A warm one answers a copy without an ID.
	Save(ctx context.Context, rt run.Runtime, o CopyOrder, said func(devices.Fetched)) (ServerAppCopy, error)
	// Bring puts a copy beside the folders of the app, for run.Copies.Swap. job names what lies there.
	Bring(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string, said func(devices.Fetched)) error
	List(ctx context.Context, app string) (ServerAppCopies, error)
	SetPlan(ctx context.Context, app string, in ServerAppCopyPlan) error
	// Delete is ErrNotFound for a copy of another app.
	Delete(ctx context.Context, app, id string) error
	// Forget deletes all copies of an app that was removed with its data.
	Forget(ctx context.Context, app string) error
	// PutAway keeps all copies of an app under name from now on, where they are, and no plan thins them out. places are
	// those its file chose. It answers what TakeBack needs to undo that. Both are part of the step of q and ask nobody else.
	PutAway(ctx context.Context, q *db.Queries, app, name string, places []string) (plan string, err error)
	TakeBack(ctx context.Context, q *db.Queries, name, app, plan string) error
}

// TurnKeeper is a Copier that can keep its turn: until leave is called, only copies with the context it answers begin.
type TurnKeeper interface {
	KeepTurn(ctx context.Context) (kept context.Context, leave func())
}

// Trier is a Copier that wants a copy put back now and then, only to see whether it would work.
type Trier interface {
	// Trial names the copy, or nothing while none is due.
	Trial(ctx context.Context, app string) string
	// Try is Bring for the trial. It holds up no other work, and whatever needs the copy more cuts it.
	Try(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string) error
	Tried(ctx context.Context, app, id string, err error) error
	// LastTrial is TrialNone, TrialWorks or TrialFails.
	LastTrial(ctx context.Context, app string) CopyTrial
}

// copyData is what Copy, Restore, Update and Downgrade keep about copies.
type copyData struct {
	// ID is the copy a Restore or Downgrade brings back.
	ID string `json:"id,omitempty"`
	// Made is the copy this job makes, named before it is begun.
	Made    string      `json:"made,omitempty"`
	Trigger CopyTrigger `json:"trigger,omitempty"`
	Keep    bool        `json:"keep,omitempty"`
	// Try is the copy to put back once this job is over, only to see whether it works.
	Try string `json:"try,omitempty"`
	// Setup is a copy an agent asked for within a setup. It is tried at once, whenever the last trial was.
	Setup bool `json:"setup,omitempty"`
	// Again says that the app is nowhere now and comes to At. With Fresh At has no data of it either.
	Again bool   `json:"again,omitempty"`
	Fresh bool   `json:"fresh,omitempty"`
	At    string `json:"at,omitempty"`
	// Seat is the disk at At it comes to.
	Seat string `json:"seat,omitempty"`
	// Halted says that the app stands still for this copy and has to start again.
	Halted bool `json:"halted,omitempty"`
	// Files brings what the app has in buckets back too. Buckets are the copies chosen for them, once they are.
	Files   bool              `json:"files,omitempty"`
	Buckets map[string]string `json:"buckets,omitempty"`
	// Lost are the buckets whose files were gone before the folders were exchanged.
	Lost []string `json:"lost,omitempty"`
	// Swapped is written before the folders are exchanged.
	Swapped bool `json:"swapped,omitempty"`
}

func (m *Manager) Copies(ctx context.Context, app string) (ServerAppCopies, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppCopies{}, err
	}
	if m.o.Copier == nil {
		return ServerAppCopies{}, ErrNotBuilt
	}
	out, err := m.o.Copier.List(ctx, app)
	if r.runs == nil || State(r.State) == Removed || r.Code == CodeNoData {
		out.First = ""
	}
	if err == nil {
		out.Files = m.keptFiles(ctx, app, out.Copies)
		plans := map[string][]ServerAppSwitch{}
		for i, c := range out.Copies {
			if _, ok := plans[c.Plan]; !ok {
				plans[c.Plan] = m.switchesOf(ctx, r, c)
			}
			out.Copies[i].Switches = plans[c.Plan]
		}
	}
	return out, err
}

func (m *Manager) SetCopyPlan(ctx context.Context, app string, in ServerAppCopyPlan) (ServerAppCopies, error) {
	if _, err := m.find(ctx, app); err != nil {
		return ServerAppCopies{}, err
	}
	if m.o.Copier == nil {
		return ServerAppCopies{}, ErrNotBuilt
	}
	if err := m.o.Copier.SetPlan(ctx, app, in); err != nil {
		return ServerAppCopies{}, err
	}
	return m.Copies(ctx, app)
}

func (m *Manager) DeleteCopy(ctx context.Context, app, id string) error {
	if _, err := m.find(ctx, app); err != nil {
		return err
	}
	if m.o.Copier == nil {
		return ErrNotBuilt
	}
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err != nil {
		return err
	}
	if last != nil && last.Status == string(JobRunning) {
		return ErrBusy
	}
	return m.o.Copier.Delete(ctx, app, id)
}

func (m *Manager) Copy(ctx context.Context, app string, by By) (ServerJob, error) {
	return m.copyFor(ctx, app, CopyByHand, by)
}

// CopyByPlan is the copy the plan of an app asks for.
func (m *Manager) CopyByPlan(ctx context.Context, app string) (ServerJob, error) {
	return m.copyFor(ctx, app, CopyPlanned, By{Key: "owner", Owner: true})
}

func (m *Manager) copyFor(ctx context.Context, app string, why CopyTrigger, by By) (ServerJob, error) {
	if m.o.Copier == nil {
		return ServerJob{}, ErrNotBuilt
	}
	if err := m.presentNow(ctx, app); err != nil {
		return ServerJob{}, err
	}
	return m.orderPart(ctx, app, Copy, by, func(_ *db.Queries, _ db.ServerApp, d *jobData) error {
		d.Copy = &copyData{Trigger: why}
		return nil
	}, Running, Starting, Failing, Stopped)
}

// Restore puts the data back with the plan it was made with, or with the present one when that plan is gone. An app that
// is nowhere, removed or lost with its machine, comes to the machine the owner names.
func (m *Manager) Restore(ctx context.Context, app string, in ServerAppRestore, by By) (ServerJob, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	is := m.present(ctx, r)
	if errors.Is(is, run.ErrAway) {
		return ServerJob{}, is
	}
	missing := errors.Is(is, ErrNoData)
	in.Keep = in.Keep && !missing
	if in.Files {
		if err := m.mayFiles(ctx, app); err != nil {
			return ServerJob{}, err
		}
	}
	return m.restore(ctx, app, in, by, missing, errors.Is(is, errEmptied))
}

// BringBack restores an app that came from another server without its data, and starts it. It is ErrBusy while a job works
// on the app, and ErrThere only when none does.
func (m *Manager) BringBack(ctx context.Context, app, copyID string) (ServerJob, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	if last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app)); err != nil || last != nil && last.Status == string(JobRunning) {
		return ServerJob{}, firstOf(err, ErrBusy)
	}
	st, err := m.stateOf(ctx, r.Machine, app)
	if err != nil || hasData(st) == nil {
		return ServerJob{}, firstOf(err, ErrThere)
	}
	if is := hasData(st); errors.Is(is, run.ErrAway) {
		return ServerJob{}, is
	}
	return m.restore(ctx, app, ServerAppRestore{Copy: copyID}, By{Key: "owner", Owner: true}, true, st != nil)
}

// BringAll leaves out what runs, what was removed and what waits for a word about another server. It goes on after an app
// that cannot come, and answers its error when none could.
func (m *Manager) BringAll(ctx context.Context) ([]ServerApp, error) {
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	var first error
	some := false
	for _, r := range rows {
		if r.Code != CodeNoData || r.State == string(Removed) || m.held(ctx, r.ID) {
			continue
		}
		if err := m.o.Returns(ctx, r.ID); err != nil {
			first = firstOf(first, err)
			continue
		}
		some = true
	}
	if !some && first != nil {
		return nil, first
	}
	return m.List(ctx)
}

func (m *Manager) restore(ctx context.Context, app string, in ServerAppRestore, by By, came, emptied bool) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	c, err := m.copyOf(ctx, app, in.Copy)
	if err != nil {
		return ServerJob{}, err
	}
	made, version := m.remade(ctx, app, c), m.copyVersion(ctx, app, c)
	to, err := m.chosen(ctx, r, r.shown(), in.Machine)
	if err != nil {
		return ServerJob{}, err
	}
	return m.orderPart(ctx, app, Restore, by, func(q *db.Queries, now db.ServerApp, d *jobData) error {
		if err := takesPlan(ctx, q, app, c, made, version, m.o.Now().Unix(), d); err != nil {
			return err
		}
		d.Copy = &copyData{ID: in.Copy, Keep: in.Keep, Files: in.Files}
		return again(ctx, q, now, to, came, emptied, d)
	}, Running, Starting, Failing, Stopped, Removed)
}

func (m *Manager) copyVersion(ctx context.Context, app string, c ServerAppCopy) int64 {
	f, err := m.o.Files.Get(ctx, app, c.Tree)
	if err != nil {
		return 0
	}
	return m.versionOf(ctx, app, c.Tree, f, nil)
}

// takesPlan has the job go back to the plan of the copy, when there is one that was agreed to.
func takesPlan(ctx context.Context, q *db.Queries, app string, c ServerAppCopy, made string, version, now int64, d *jobData) error {
	row, err := some(q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: c.Plan}))
	if err != nil {
		return err
	}
	if row == nil && made != "" {
		if err := bringPlan(ctx, q, app, c, made, version, now); err != nil {
			return err
		}
		d.Plan = c.Plan
	}
	if row != nil && row.ApprovedAt > 0 {
		d.Plan = c.Plan
	}
	return nil
}

// remade is the plan of a copy whose row is gone, read once more from the files the copy names. It is empty unless exactly
// the plan that ran then comes out.
func (m *Manager) remade(ctx context.Context, app string, c ServerAppCopy) string {
	if c.Tree == "" {
		return ""
	}
	f, err := m.o.Files.Get(ctx, app, c.Tree)
	if err != nil {
		return ""
	}
	p, lines := m.parse(ctx, app, f)
	if p.App != app || spec.Blocked(lines) {
		return ""
	}
	if p.Title == "" {
		p.Title = p.App
	}
	for i, s := range p.Services {
		if s.Image.Digest != "" {
			continue
		}
		for _, was := range c.Images {
			if name, digest, _ := strings.Cut(was, "@"); name == s.Image.String() {
				p.Services[i].Image.Digest = digest
				break
			}
		}
	}
	hash, err := spec.Hash(p)
	if err != nil || hash != c.Plan || spec.Check(p) != nil {
		return ""
	}
	b, err := spec.Encode(p)
	if err != nil {
		return ""
	}
	return string(b)
}

// bringPlan writes the row of such a plan, older than the newest one. The owner agrees to it with the copy.
func bringPlan(ctx context.Context, q *db.Queries, app string, c ServerAppCopy, plan string, version, now int64) error {
	at := c.Created
	newest, err := some(q.ServerAppPlanNewest(ctx, app))
	if err != nil {
		return err
	}
	if newest != nil {
		at = min(at, newest.CreatedAt-1)
	}
	if err := q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: app, Hash: c.Plan, Plan: plan, Tree: c.Tree, PackVersion: version, CreatedAt: at}); err != nil {
		return err
	}
	_, err = q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: now, ApprovedBy: "owner", App: app, Hash: c.Plan})
	return err
}

// again finds out whether the app is nowhere now, and takes its next placement then. The row changes with the switch. emptied
// says that its disk is there without its files.
func again(ctx context.Context, q *db.Queries, now db.ServerApp, to *machines.AppMachine, came, emptied bool, d *jobData) error {
	gone, err := lost(ctx, q, now.Machine)
	if err != nil {
		return err
	}
	at := now.Machine
	if gone {
		at = ""
	}
	if to != nil {
		at = key(*to)
	}
	switch {
	case !gone && at != now.Machine:
		return ErrState
	case !gone && State(now.State) != Removed && now.Code != CodeGone && !came:
		return nil
	}
	if at != "" {
		if row, err := some(q.MachineGet(ctx, at)); err != nil || row == nil || row.State != joined {
			return firstOf(err, ErrFit)
		}
	}
	old, err := q.WaysBackOf(ctx, thingPrefix+now.ID)
	if err != nil {
		return err
	}
	// Only a new machine has nothing of the app that could be kept. One the app moved away from has its old side.
	fresh := gone && !slices.ContainsFunc(old, func(r db.WaysBack) bool { return r.Kind == WayMove && r.Machine == at })
	d.Copy.Again, d.Copy.Fresh, d.Copy.At, d.Wanted = true, fresh, at, true
	d.Copy.Keep = d.Copy.Keep && !fresh
	if d.Copy.Seat, err = comesTo(ctx, q, now, old, at, emptied || !came && !gone && State(now.State) == Removed); err != nil {
		return err
	}
	d.Placement, err = q.ServerAppPlacementNext(ctx, now.ID)
	return err
}

func (m *Manager) copyOf(ctx context.Context, app, id string) (ServerAppCopy, error) {
	if m.o.Copier == nil {
		return ServerAppCopy{}, ErrNotBuilt
	}
	all, err := m.o.Copier.List(ctx, app)
	if err != nil {
		return ServerAppCopy{}, err
	}
	for _, c := range all.Copies {
		if c.ID == id && c.Status == "done" {
			return c, nil
		}
	}
	return ServerAppCopy{}, ErrNotFound
}
