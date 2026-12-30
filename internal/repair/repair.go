package repair

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/work"
	"github.com/popcan-app/popcan/internal/workspace"
)

var (
	ErrNotFailed = errors.New("repair: the run did not fail at a checkpoint or check")
	ErrLimit     = errors.New("repair: too many repairs of this skill for now")
	ErrOff       = errors.New("repair: the agent is not available")
)

const (
	Asker = "repair"

	StatusAsked    = "asked"
	StatusRunning  = "running"
	StatusFixed    = "fixed"
	StatusUnfixed  = "unfixed"
	StatusDeclined = "declined"
	// StatusFlaky: the failed run went on without a change of its code when the repair tried it again, so no agent was asked.
	StatusFlaky = "flaky"

	PolicyOff  = "off"
	PolicyAsk  = "ask"
	PolicyAuto = "auto"

	DefaultWait     = 15 * time.Minute
	MaxPerSignature = 2
	MaxPerSkill     = 3
	// MaxFlaky failures of one signature in a day are tried again before an agent is asked; flaky repairs spend no other limit.
	MaxFlaky   = 3
	window     = 24 * time.Hour
	maxSummary = 1500
	keep       = 30 * 24 * time.Hour
)

var callers = []string{"task", "wallet", "widget", "page", skills.CallerSource, skills.CallerCheck}

type Runs interface {
	OnFinish(func(runs.SkillRun))
	TakeLease(id string) (func(), bool)
	Get(ctx context.Context, id string) (runs.SkillRun, error)
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Wait(ctx context.Context, id string, max time.Duration) (runs.SkillRun, error)
	List(ctx context.Context, skill, task string, limit int) ([]runs.SkillRun, error)
}

type Skills interface {
	Get(ctx context.Context, slug string) (skills.Skill, error)
	RunSteps(ctx context.Context, wk, run string) ([]skills.RecordedStep, bool, error)
	EditedBy(slug string) (workspace.Lease, bool)
	Hold(ctx context.Context, c skills.Caller, label, slug string) error
	ReleaseBackground(c skills.Caller, slug string)
	TitleFixes(c skills.Caller, title string)
	Untitle(c skills.Caller)
	FixApplied(ctx context.Context, slug, tree string) (skills.SkillApply, []skills.FileDiff, bool)
	FixReasons(ctx context.Context, slug, from, to string) []string
}

type Agent interface {
	Check(ctx context.Context, connection string) error
	CreateOn(ctx context.Context, title, source, taskID, event string) (agent.Chat, error)
	Send(ctx context.Context, id, text string) (agent.Chat, error)
	Wait(ctx context.Context, id string, max time.Duration) (agent.Chat, error)
	Cancel(id string) bool
}

type Works interface {
	Get(id, owner string) (*work.Work, error)
}

type Tasks interface {
	Repairing(ctx context.Context, taskID, runID string)
	Repaired(ctx context.Context, taskID, runID, resumed, status string)
	// Outside is who from outside had a say in what the task runs, or nothing.
	Outside(ctx context.Context, taskID string) (string, error)
}

type Asks interface {
	Ask(ctx context.Context, runID, title, body string) error
}

type Deps struct {
	Q      *db.Queries
	Runs   Runs
	Skills Skills
	Agent  Agent
	Works  Works
	Tasks  Tasks
	Asks   Asks
	Now    func() time.Time
	Wait   time.Duration
	// Retry tries tasks again after a transient failure; without it they are only left alone.
	Retry   Retrier
	Reports Reports
	Offline *Offline
	// Shown tells whether the owner sees what the sources of a module feed; without it no source is repaired.
	Shown func(ctx context.Context, slug string) bool
	// Newer is nil for a module that came with no pack. Else it looks at the source of the pack, which may last, and says whether
	// a newer version was offered to the owner in place of a repair.
	Newer func(ctx context.Context, slug string) func() bool
}

type Repair struct {
	ID      string `json:"id"`
	Run     string `json:"run"`
	Status  string `json:"status" enum:"asked,running,fixed,unfixed,declined,flaky"`
	Chat    string `json:"chat,omitempty"`
	Resumed string `json:"resumed,omitempty"`
	Ref     string `json:"-"`

	probe string
	// settled: the agent did its work or the owner said no, so the same failure of the same code is not taken up again.
	settled bool
}

type Service struct {
	d       Deps
	mu      sync.Mutex
	running map[string]string
	chats   map[string]string
	offline *Offline
	handed  map[string]*work.Work
	done    []func(Repair)
	base    context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup
	closed  bool
}

func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Wait <= 0 {
		d.Wait = DefaultWait
	}
	if d.Offline == nil {
		d.Offline = NewOffline(d.Now)
	}
	base, stop := context.WithCancel(context.Background())
	return &Service{d: d, running: map[string]string{}, chats: map[string]string{}, offline: d.Offline, handed: map[string]*work.Work{}, base: base, stop: stop}
}

// Offline is the server's own view of its network, shared with whatever pauses network work.
func (s *Service) Offline() *Offline { return s.offline }

func (s *Service) Start(ctx context.Context) {
	now := s.d.Now()
	_ = s.d.Q.FailInterruptedRepairs(ctx, now.Unix())
	_ = s.d.Q.PruneRepairs(ctx, now.Add(-keep).Unix())
	s.Restore(ctx)
	s.offline.OnBack(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.closed {
			s.wg.Go(func() { s.catchUp(s.base) })
		}
	})
	s.d.Runs.OnFinish(s.finished)
}

func (s *Service) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.stop()
	s.wg.Wait()
	return nil
}

func (s *Service) OnDone(f func(Repair)) {
	s.mu.Lock()
	s.done = append(s.done, f)
	s.mu.Unlock()
}

// WorkFor is the work a repair chat inherited from the failed run, lease included.
func (s *Service) WorkFor(chat string) (*work.Work, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.handed[chat]
	return w, ok
}

func policy(sk skills.Skill) string {
	if sk.Meta.Repair == "" {
		return PolicyAuto
	}
	return sk.Meta.Repair
}

func (s *Service) finished(r runs.SkillRun) {
	s.watch(s.base, r)
	if r.TaskID != "" && (r.Status == runs.StatusDone || r.Status == runs.StatusFailed && Classify(r) != skills.ClassTransient) {
		s.recovered(s.base, r.TaskID)
	}
	if r.Status != runs.StatusFailed || r.Failure == nil || r.ResumeOf != "" || !slices.Contains(callers, r.CallerKind) {
		return
	}
	switch Classify(r) {
	case skills.ClassLocal:
		return
	case skills.ClassTransient:
		if !s.transient(s.base, r) {
			return
		}
	}
	ctx := s.base
	if ownersRun(r) {
		ctx = agent.AsOwner(ctx)
	}
	sk, err := s.d.Skills.Get(ctx, r.Skill)
	if err != nil || policy(sk) == PolicyOff || paidFromWidget(r, sk) || s.d.Agent.Check(ctx, "") != nil {
		return
	}
	if l, held := s.d.Skills.EditedBy(r.Skill); held && !l.Background {
		return
	}
	if s.limited(ctx, r) != nil || ofSource(r) && (s.seen(ctx, r) || !s.shown(ctx, r)) {
		return
	}
	if s.d.Newer != nil {
		if newer := s.d.Newer(ctx, r.Skill); newer != nil {
			release, _ := s.d.Runs.TakeLease(r.ID)
			s.wg.Go(func() {
				if !newer() {
					s.take(ctx, r, sk, release)
				} else if release != nil {
					release()
				}
			})
			return
		}
	}
	s.take(ctx, r, sk, nil)
}

func (s *Service) take(ctx context.Context, r runs.SkillRun, sk skills.Skill, release func()) {
	if policy(sk) == PolicyAsk && !ofSource(r) {
		if release != nil {
			release()
		}
		s.ask(ctx, r)
		return
	}
	if release == nil {
		release, _ = s.d.Runs.TakeLease(r.ID)
	}
	if ofSource(r) || r.Failure.Kind != skills.FailedHandoff && !agent.ForClient(r.CallerKind, r.CallerID) && !s.oftenFlaky(ctx, r) {
		s.wg.Go(func() { s.confirm(ctx, r, release) })
		return
	}
	if _, err := s.start(ctx, r, release, ""); err != nil && release != nil {
		release()
	}
}

func (s *Service) ask(ctx context.Context, r runs.SkillRun) {
	if s.d.Asks == nil {
		return
	}
	id := s.record(ctx, r, StatusAsked)
	if id == "" {
		return
	}
	title := "Repair " + named(r) + "?"
	if err := s.d.Asks.Ask(ctx, r.ID, title, question(r)); err != nil {
		s.close(ctx, Repair{ID: id, Run: r.ID, Status: StatusDeclined}, "", r)
	}
}

// confirm tries the failed run again from its failed step before an agent is asked: when it goes on, the failure was flaky.
func (s *Service) confirm(ctx context.Context, r runs.SkillRun, release func()) {
	s.mu.Lock()
	if _, busy := s.running[r.Skill]; busy {
		s.mu.Unlock()
		if release != nil {
			release()
		}
		return
	}
	s.running[r.Skill] = ""
	s.mu.Unlock()
	var w *work.Work
	if release != nil && r.Work != "" {
		w, _ = s.d.Works.Get(r.Work, r.CallerKind+":"+r.CallerID)
	}
	tasks := s.d.Tasks != nil && r.TaskID != ""
	if tasks {
		s.d.Tasks.Repairing(ctx, r.TaskID, r.ID)
	}
	bg := context.WithoutCancel(ctx)
	x, ok := s.resume(bg, r, w)
	s.mu.Lock()
	delete(s.running, r.Skill)
	s.mu.Unlock()
	if ok && x.Status == runs.StatusDone {
		if release != nil {
			release()
		}
		if tasks {
			s.d.Tasks.Repaired(bg, r.TaskID, r.ID, x.ID, x.Status)
		}
		if ofSource(r) && s.oftenFlaky(bg, r) {
			return
		}
		if id := s.record(bg, r, StatusRunning); id != "" {
			s.close(bg, Repair{ID: id, Run: r.ID, Status: StatusFlaky, Resumed: x.ID}, "", r)
		}
		return
	}
	if ofSource(r) {
		p := s.confirmed(ctx, r, x, ok)
		if p != PolicyAuto && release != nil {
			release()
		}
		switch p {
		case PolicyOff:
			return
		case PolicyAsk:
			s.ask(ctx, r)
			return
		}
	}
	if _, err := s.start(ctx, r, release, x.ID); err != nil {
		if release != nil {
			release()
		}
		if tasks {
			s.d.Tasks.Repaired(bg, r.TaskID, r.ID, "", runs.StatusFailed)
		}
	}
}

// paidFromWidget is a run the owner confirmed once: a repair would run it again without asking.
func paidFromWidget(r runs.SkillRun, sk skills.Skill) bool {
	return skills.Tapped(r.CallerKind) && slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.Name == r.Function && skills.Pays(f) })
}

// Answer starts the repair the owner agreed to in the Inbox; the repair it returns names its chat.
func (s *Service) Answer(ctx context.Context, runID string, yes bool) (Repair, error) {
	r, err := s.d.Runs.Get(ctx, runID)
	if err != nil {
		return Repair{}, err
	}
	declined, err := s.decline(ctx, r, !yes)
	if err != nil || !yes || r.Failure == nil {
		return declined, err
	}
	return s.start(agent.AsOwner(s.base), r, nil, "")
}

// Expired closes the question about a run that nobody answered: a source that fails the same way asks again.
func (s *Service) Expired(ctx context.Context, runID string) error {
	r, err := s.d.Runs.Get(ctx, runID)
	if err != nil {
		return err
	}
	_, err = s.decline(ctx, r, false)
	return err
}

func (s *Service) decline(ctx context.Context, r runs.SkillRun, settled bool) (Repair, error) {
	row, err := s.d.Q.AskedRepair(ctx, r.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return Repair{}, ErrNotFailed
	}
	if err != nil {
		return Repair{}, err
	}
	rep := Repair{ID: row.ID, Run: r.ID, Status: StatusDeclined, settled: settled}
	s.close(ctx, rep, "", r)
	return rep, nil
}

// ownersRun is true for the owner's own tasks, Wallet passes and the sources of approved modules, which only the schedule and the owner start. A task an API token made or started runs as that token.
func ownersRun(r runs.SkillRun) bool {
	return r.CallerKind == "wallet" || ofSource(r) || r.CallerKind == "task" && r.CallerID == r.TaskID
}

// Repair repairs a failed run on the owner's request: no lease is kept, the agent takes its own.
type RepairItem struct {
	ID          string   `json:"id"`
	Run         string   `json:"run"`
	Ref         string   `json:"ref"`
	Status      string   `json:"status" enum:"asked,running,fixed,unfixed,declined,flaky"`
	Chat        string   `json:"chat,omitempty"`
	Resumed     string   `json:"resumed,omitempty"`
	CreatedAt   int64    `json:"createdAt"`
	FinishedAt  int64    `json:"finishedAt,omitempty"`
	Verdict     *Verdict `json:"verdict,omitempty" doc:"What the agent said it found; the status is the server's own"`
	RegressedAt int64    `json:"regressedAt,omitempty" doc:"A run after the fix failed the same way"`
}

func itemOf(r db.Repair) RepairItem {
	return RepairItem{
		ID: r.ID, Run: r.Run, Ref: r.Ref, Status: r.Status, Chat: r.Chat, Resumed: r.Resumed, CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt,
		Verdict: verdictOf(r.Verdict), RegressedAt: r.RegressedAt,
	}
}

// List returns a skill's repairs of the last 30 days, newest first, at most 50.
func (s *Service) List(ctx context.Context, skill string) ([]RepairItem, error) {
	rows, err := s.d.Q.RepairsSince(ctx, db.RepairsSinceParams{Skill: skill, CreatedAt: s.d.Now().Add(-keep).Unix()})
	if err != nil {
		return nil, err
	}
	out := make([]RepairItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, itemOf(r))
	}
	return out, nil
}

func (s *Service) Repair(ctx context.Context, runID string) (Repair, error) {
	r, err := s.d.Runs.Get(ctx, runID)
	if err != nil {
		return Repair{}, err
	}
	if r.Status != runs.StatusFailed || r.Failure == nil || r.CallerKind == skills.CallerVisitor {
		return Repair{}, ErrNotFailed
	}
	if s.d.Agent.Check(agent.AsOwner(ctx), "") != nil {
		return Repair{}, ErrOff
	}
	return s.start(agent.AsOwner(s.base), r, nil, "")
}

func (s *Service) limited(ctx context.Context, r runs.SkillRun) error {
	s.mu.Lock()
	_, busy := s.running[r.Skill]
	s.mu.Unlock()
	if busy {
		return ErrLimit
	}
	rows, err := s.d.Q.RepairsSince(ctx, db.RepairsSinceParams{Skill: r.Skill, CreatedAt: s.d.Now().Add(-window).Unix()})
	if err != nil {
		return ErrLimit
	}
	sig, same, all := r.Failure.Signature(), 0, 0
	for _, row := range rows {
		if row.Status == StatusDeclined || row.Status == StatusFlaky {
			if ofSource(r) && row.Status == StatusDeclined && row.Signature == sig {
				same++
			}
			continue
		}
		all++
		if row.Signature != sig {
			continue
		}
		same++
		if row.Status == StatusFixed && row.FixedTree == r.Failure.TreeHash {
			return ErrLimit
		}
	}
	most := MaxPerSignature
	if ofSource(r) {
		most = 1
	}
	if same >= most || all >= MaxPerSkill {
		return ErrLimit
	}
	return nil
}

// oftenFlaky is a failure that passed when tried again MaxFlaky times within a day: an agent looks at it instead.
func (s *Service) oftenFlaky(ctx context.Context, r runs.SkillRun) bool {
	rows, err := s.d.Q.RepairsSince(ctx, db.RepairsSinceParams{Skill: r.Skill, CreatedAt: s.d.Now().Add(-window).Unix()})
	if err != nil {
		return true
	}
	sig, n := r.Failure.Signature(), 0
	for _, row := range rows {
		if row.Status == StatusFlaky && row.Signature == sig {
			n++
		}
	}
	return n >= MaxFlaky
}

func (s *Service) record(ctx context.Context, r runs.SkillRun, status string) string {
	id := ids.New("rep_")
	if err := s.d.Q.InsertRepair(ctx, db.InsertRepairParams{
		ID: id, Skill: r.Skill, Ref: r.Ref, Signature: r.Failure.Signature(), Tree: r.Failure.TreeHash, Run: r.ID, Status: status, CreatedAt: s.d.Now().Unix(),
	}); err != nil {
		return ""
	}
	return id
}

func (s *Service) start(ctx context.Context, r runs.SkillRun, release func(), probe string) (Repair, error) {
	s.mu.Lock()
	if _, busy := s.running[r.Skill]; busy {
		s.mu.Unlock()
		return Repair{}, ErrLimit
	}
	s.running[r.Skill] = ""
	s.mu.Unlock()
	if err := s.d.Skills.Hold(skills.AsBackground(ctx), caller(), "the repair of "+r.Ref, r.Skill); err != nil {
		s.free(r.Skill, "")
		return Repair{}, err
	}
	rep := Repair{ID: s.record(ctx, r, StatusRunning), Run: r.ID, Status: StatusRunning, probe: probe}
	if rep.ID == "" {
		s.free(r.Skill, "")
		return Repair{}, ErrLimit
	}
	var w *work.Work
	if release != nil && r.Work != "" {
		w, _ = s.d.Works.Get(r.Work, r.CallerKind+":"+r.CallerID)
	}
	chat, err := s.d.Agent.CreateOn(ctx, "Repair "+r.Ref, agent.SourceRepair, r.TaskID, s.outside(ctx, r))
	if err != nil {
		s.free(r.Skill, "")
		s.close(ctx, Repair{ID: rep.ID, Run: r.ID, Status: StatusUnfixed}, "", r)
		return Repair{}, err
	}
	rep.Chat = chat.ID
	s.d.Skills.ReleaseBackground(caller(), r.Skill)
	if err := s.d.Skills.Hold(skills.AsBackground(ctx), editor(chat.ID), "the repair of "+r.Ref, r.Skill); err != nil {
		s.free(r.Skill, chat.ID)
		s.close(ctx, Repair{ID: rep.ID, Run: r.ID, Status: StatusUnfixed, Chat: chat.ID}, "", r)
		return Repair{}, err
	}
	s.d.Skills.TitleFixes(editor(chat.ID), FixTitle(r))
	s.mu.Lock()
	s.running[r.Skill] = chat.ID
	s.chats[chat.ID] = rep.ID
	if w != nil {
		s.handed[chat.ID] = w
	}
	s.mu.Unlock()
	if s.d.Tasks != nil && r.TaskID != "" {
		s.d.Tasks.Repairing(ctx, r.TaskID, r.ID)
	}
	s.wg.Go(func() { s.run(ctx, r, rep, w, release) })
	return rep, nil
}

func (s *Service) outside(ctx context.Context, r runs.SkillRun) string {
	from := outside(r)
	if from == "" && r.TaskID != "" && s.d.Tasks != nil {
		from, _ = s.d.Tasks.Outside(ctx, r.TaskID)
	}
	return from
}

// outside is the kind of event, or of caller from outside, whose words are in the run.
func outside(r runs.SkillRun) string {
	if r.Event == "" && skills.Outside(r.CallerKind) {
		return r.CallerKind
	}
	return r.Event
}

func caller() skills.Caller { return skills.Caller{Kind: "agent", ID: agent.CallerID} }

// editor is who the tools of a repair's chat run as: its draft and its lease are the chat's own.
func editor(chat string) skills.Caller {
	c := caller()
	c.Draft = chat
	return c
}

// Yield stops the repair of a skill somebody edits now; it ends unfixed.
func (s *Service) Yield(skill string) {
	s.mu.Lock()
	chat := s.running[skill]
	s.mu.Unlock()
	if chat != "" {
		s.d.Agent.Cancel(chat)
	}
}

func (s *Service) free(skill, chat string) {
	s.d.Skills.ReleaseBackground(editor(chat), skill)
	if chat != "" {
		s.d.Skills.Untitle(editor(chat))
	}
	s.mu.Lock()
	delete(s.running, skill)
	delete(s.chats, chat)
	s.mu.Unlock()
}

func (s *Service) run(ctx context.Context, r runs.SkillRun, rep Repair, w *work.Work, release func()) {
	status, fixedTree := runs.StatusFailed, ""
	defer func() {
		s.mu.Lock()
		delete(s.handed, rep.Chat)
		s.mu.Unlock()
		if release != nil {
			release()
		}
		if s.d.Tasks != nil && r.TaskID != "" {
			s.d.Tasks.Repaired(context.WithoutCancel(ctx), r.TaskID, r.ID, rep.Resumed, status)
		}
		s.free(r.Skill, rep.Chat)
		s.close(context.WithoutCancel(ctx), rep, fixedTree, r)
	}()
	rep.Status = StatusUnfixed
	if l, held := s.d.Skills.EditedBy(r.Skill); held && !l.Background {
		return
	}
	old, err := s.d.Skills.Get(ctx, r.Skill)
	// The agent would go on with its own rights, which a client's run never had.
	once := err != nil || paidFromWidget(r, old) || agent.ForClient(r.CallerKind, r.CallerID)
	if _, err := s.d.Agent.Send(ctx, rep.Chat, summary(r, s.background(ctx, r, rep.ID)...)); err == nil {
		c, err := s.d.Agent.Wait(ctx, rep.Chat, s.d.Wait)
		rep.settled = err == nil && worked(c)
		if err != nil || c.Status == agent.StatusRunning {
			s.d.Agent.Cancel(rep.Chat)
			_, _ = s.d.Agent.Wait(context.WithoutCancel(ctx), rep.Chat, 10*time.Second)
		}
	}
	bg := context.WithoutCancel(ctx)
	sk, err := s.d.Skills.Get(bg, r.Skill)
	fixed := err == nil && sk.TreeHash != r.Failure.TreeHash
	// A problem a step handed over may be out of the way without a change of the code.
	handed := r.Failure.Kind == skills.FailedHandoff
	resumed, ok := s.resumedBy(bg, r, rep.probe)
	if fixed && !ok && !once {
		resumed, ok = s.resume(bg, r, w)
	}
	if fixed {
		fixedTree = sk.TreeHash
	}
	if ok {
		rep.Resumed, status = resumed.ID, resumed.Status
		if resumed.Status == runs.StatusDone && (fixed || handed) {
			rep.Status = StatusFixed
		}
	}
}

// worked tells whether the agent had its turn, rather than being stopped or cut off by its provider. One that used up
// the time, steps or tokens of a repair had it.
func worked(c agent.Chat) bool {
	return c.Error == "" || c.Error == errtext.Of(agent.ErrSteps) || c.InputTokens+c.OutputTokens >= agent.RepairTokens
}

func (s *Service) resumedBy(ctx context.Context, r runs.SkillRun, probe string) (runs.SkillRun, bool) {
	list, err := s.d.Runs.List(ctx, r.Skill, "", 50)
	if err != nil {
		return runs.SkillRun{}, false
	}
	for _, x := range list {
		if x.ResumeOf == r.ID && x.ID != probe && x.Status != runs.StatusQueued && x.Status != runs.StatusRunning {
			return x, true
		}
	}
	return runs.SkillRun{}, false
}

func (s *Service) resume(ctx context.Context, r runs.SkillRun, w *work.Work) (runs.SkillRun, bool) {
	steps, outside, err := s.d.Skills.RunSteps(ctx, r.Work, r.ID)
	if err != nil || outside {
		return runs.SkillRun{}, false
	}
	from, err := skills.ResumeFrom(steps, 0)
	if err != nil {
		return runs.SkillRun{}, false
	}
	req := runs.Request{
		Ref: r.Ref, Params: r.Params, Caller: caller(), CallerLabel: agent.CallerLabel, Profile: r.Profile, Display: r.Display,
		Resume: &skills.Resume{From: from, Steps: steps}, ResumeOf: r.ID, Work: w, KeptFor: r.TaskID, Event: r.Event, ForTask: r.ForTask,
	}
	x, err := s.d.Runs.Submit(ctx, req)
	if err != nil {
		return runs.SkillRun{}, false
	}
	x, err = s.d.Runs.Wait(ctx, x.ID, 5*time.Minute)
	return x, err == nil
}

func (s *Service) close(ctx context.Context, rep Repair, fixedTree string, r runs.SkillRun) {
	rep.Ref = r.Ref
	watch, settled := int64(0), int64(0)
	if rep.settled || rep.Status == StatusFixed {
		settled = 1
	}
	if rep.Status == StatusFixed {
		watch = Watch
	}
	_ = s.d.Q.FinishRepair(ctx, db.FinishRepairParams{ID: rep.ID, Status: rep.Status, Chat: rep.Chat, FixedTree: fixedTree, Resumed: rep.Resumed, FinishedAt: s.d.Now().Unix(), Watch: watch, Settled: settled})
	if rep.Status == StatusDeclined {
		return
	}
	s.report(ctx, rep, r)
	s.mu.Lock()
	fs := slices.Clone(s.done)
	s.mu.Unlock()
	for _, f := range fs {
		f(rep)
	}
}

const (
	maxEarlier     = 3
	maxEarlierLine = 150
	maxBackground  = 500
)

// background is what the server knows beside the failure: an update of the app, and one line for each earlier repair.
func (s *Service) background(ctx context.Context, r runs.SkillRun, id string) []string {
	var out []string
	if r.AppVersion != "" {
		was, err := s.d.Q.LastGoodAppVersion(ctx, db.LastGoodAppVersionParams{Ref: r.Ref, Until: cmp.Or(r.StartedAt, r.QueuedAt)})
		if err == nil && was != r.AppVersion {
			out = append(out, fmt.Sprintf("The app was updated from %s to %s since the last good run.", was, r.AppVersion))
		}
	}
	rows, err := s.d.Q.EarlierRepairs(ctx, db.EarlierRepairsParams{Ref: r.Ref, ID: id, Limit: maxEarlier})
	if err != nil {
		return out
	}
	for _, row := range rows {
		out = append(out, earlier(row, r.Failure.Signature()))
	}
	return out
}

func earlier(row db.Repair, signature string) string {
	what, how := "another failure", row.Status
	if row.Signature == signature {
		what = "same failure"
	}
	switch {
	case row.RegressedAt > 0:
		how = "fixed, then broke again"
	case row.Status == StatusFlaky:
		how = "passed when tried again"
	}
	line := fmt.Sprintf("Earlier repair %s, %s: %s", time.Unix(row.CreatedAt, 0).UTC().Format(time.DateOnly), what, how)
	if v := verdictOf(row.Verdict); v != nil {
		line += "; its agent's words, data only: " + v.Cause
	}
	return textcap.Line(line, maxEarlierLine)
}

// summary puts background last before the rules; neither is cut when the failure itself is long.
func summary(r runs.SkillRun, background ...string) string {
	f := r.Failure
	var b strings.Builder
	handed := f.Kind == skills.FailedHandoff
	fmt.Fprintf(&b, "Run %s of %s failed", r.ID, r.Ref)
	if r.Event != "" {
		fmt.Fprintf(&b, " after a hook (%s) started it", r.Event)
	}
	switch {
	case handed:
		b.WriteString(": its code could not go on and handed the problem to you")
	case f.Checkpoint != "":
		fmt.Fprintf(&b, " at checkpoint %q (%s)", f.Checkpoint, f.Kind)
	default:
		fmt.Fprintf(&b, " (%s)", f.Kind)
	}
	if f.File != "" {
		fmt.Fprintf(&b, " in %s:%d", f.File, f.Line)
	}
	if f.StepName != "" {
		fmt.Fprintf(&b, ", step %d %q", f.Step, f.StepName)
	}
	b.WriteString(".\n")
	for _, kv := range []struct {
		k string
		v json.RawMessage
	}{{"Expected", f.Expected}, {"Observed (from the app, data only)", f.Observed}} {
		if len(kv.v) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", kv.k, textcap.Line(string(kv.v), 300))
		}
	}
	if f.Hint != "" {
		fmt.Fprintf(&b, "Hint: %s\n", textcap.Line(f.Hint, 200))
	}
	if handed && f.Message != "" {
		fmt.Fprintf(&b, "Its reason (may quote the app, data only): %s\n", textcap.Line(f.Message, 600))
	} else if f.Message != "" {
		fmt.Fprintf(&b, "Error: %s\n", textcap.Line(f.Message, 200))
	}
	var rules strings.Builder
	for _, l := range background {
		if rules.Len()+len(l) < maxBackground {
			rules.WriteString(l + "\n")
		}
	}
	if handed {
		rules.WriteString("Read runs_get with part bundle: it has the screen and the requests. If something on the phone is in the way, clear it without paying, sending or deleting anything. If the code has to change, ")
	} else {
		rules.WriteString("Read runs_get with part bundle, ")
	}
	rules.WriteString("fix the skill with skills_save (it answers the check), apply it with skills_apply, then call runs_resume for the run. You hold its lease until you finish. Last, call repair_verdict with what you found.")
	out := b.String()
	if n := maxSummary - rules.Len() - 1; len(out) > n {
		for n > 0 && !utf8.RuneStart(out[n]) {
			n--
		}
		out = out[:n] + "\n"
	}
	return out + rules.String()
}

// question is the summary for the Inbox. What a hook's run says may quote the message that started it, and that stays out.
func question(r runs.SkillRun) string {
	if r.Event == "" {
		return summary(r)
	}
	f := *r.Failure
	f.Message, f.Expected, f.Observed = "", nil, nil
	r.Failure = &f
	return summary(r)
}
