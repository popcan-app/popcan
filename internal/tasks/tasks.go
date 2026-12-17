package tasks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("tasks: not found")
	ErrInvalid     = errors.New("tasks: invalid task")
	ErrTooMany     = errors.New("tasks: too many tasks")
	ErrUnavailable = errors.New("tasks: agent tasks are unavailable")
	ErrStorage     = errors.New("tasks: storage failure")
	// ErrLimits: only the owner sets, raises or drops the sending limits of a task.
	ErrLimits = errors.New("tasks: only the owner changes a task's sending limits")
	// ErrRecent: the owner has to sign in again before they raise a sending limit.
	ErrRecent   = errors.New("tasks: raising a sending limit needs a recent sign-in")
	ErrTooOften = errors.New("tasks: an agent's schedule may not run more often than every 15 minutes")
)

const (
	KindScript = "script"
	KindAgent  = "agent"

	MaxTasks     = 500
	MaxPrompt    = 4000
	MaxParams    = 16 << 10
	MaxScheduled = 5

	MaxAgentTasks = 20
	MinAgentGap   = 15 * time.Minute
	maxEarly      = 256

	StatusStarted   = "running"
	StatusSkipped   = "skipped"
	StatusRepairing = "awaiting-repair"
	// StatusWaiting: the last run waits for the owner to sign in and goes on after the answer; slots pass meanwhile.
	StatusWaiting = "waiting"
	// maxWaiting is longer than any request to the owner stays open: a wait nobody ended must not stop the schedule for good.
	maxWaiting = 25 * time.Hour
	// StatusPaused: the skill's app is not installed on the phone; the slot passes without a run.
	StatusPaused = "paused"
	// StatusAppMissing: an app the function needs is not installed on the phone; the slot passes without a run.
	StatusAppMissing = "app-missing"
	// StatusEditing: somebody edits the skill; the slot passes without a run.
	StatusEditing = "skipped-editing"
)

var Events = []string{"server-started", "device-started", "apk-installed"}

type Task struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Kind       string          `json:"kind" enum:"script,agent"`
	Enabled    bool            `json:"enabled"`
	Cron       string          `json:"cron,omitempty"`
	Event      string          `json:"event,omitempty"`
	Ref        string          `json:"ref,omitempty"`
	Params     json.RawMessage `json:"params,omitempty"`
	Prompt     string          `json:"prompt,omitempty"`
	Profile    int             `json:"profile"`
	Display    int             `json:"display"`
	NextAt     int64           `json:"nextAt,omitempty"`
	LastAt     int64           `json:"lastAt,omitempty"`
	LastStatus string          `json:"lastStatus,omitempty"`
	LastRunID  string          `json:"lastRunId,omitempty"`
	TokenID    string          `json:"tokenId,omitempty" doc:"The API token that last saved the task and whose scopes limit it; empty for the owner's tasks"`
	Agent      string          `json:"agent,omitempty" doc:"The agent that last saved the task through its tools and whose scopes limit it, as an owner key (agent:builtin)"`
	AgentLabel string          `json:"agentLabel,omitempty" doc:"The name of that agent when it saved the task"`
	Connection string          `json:"agentConnection,omitempty" doc:"The agent connection of the chat that saved the task; its prompt runs there"`
	CreatedAt  int64           `json:"createdAt"`
	UpdatedAt  int64           `json:"updatedAt"`

	Limits *sendlimits.SendLimitSet `json:"sendLimits,omitempty" doc:"The owner's limits on the SMS and mail this task sends without asking; missing means only the server's limits"`
}

type Input struct {
	Name    string          `json:"name" minLength:"1" maxLength:"120"`
	Kind    string          `json:"kind" enum:"script,agent"`
	Enabled bool            `json:"enabled"`
	Cron    string          `json:"cron,omitempty" maxLength:"120"`
	Event   string          `json:"event,omitempty" maxLength:"40"`
	Ref     string          `json:"ref,omitempty" maxLength:"130"`
	Params  json.RawMessage `json:"params,omitempty"`
	Prompt  string          `json:"prompt,omitempty" maxLength:"4000"`
	Profile int             `json:"profile,omitempty" minimum:"0" maximum:"999"`
	Display int             `json:"display,omitempty" minimum:"0" maximum:"64"`

	Limits *sendlimits.SendLimitSet `json:"sendLimits,omitempty" doc:"Left out, the limits stay as they are. Only the owner may change them, and raise them only soon after signing in"`
}

// Limits keeps the sending limits of tasks (sendlimits.Service).
type Limits interface {
	Task(ctx context.Context, id string) (sendlimits.SendLimitSet, error)
	Tasks(ctx context.Context) (map[string]sendlimits.SendLimitSet, error)
	SetTask(ctx context.Context, id string, l sendlimits.SendLimitSet) error
	TaskGone(ctx context.Context, id string) error
}

type Runs interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Active() (running, queued []runs.SkillRun)
}

type Agent interface {
	// RunTask starts an AI task; owner is false when an API token made it or started this run.
	RunTask(ctx context.Context, t Task, owner bool) (runID string, err error)
}

type Service struct {
	q         *db.Queries
	runs      Runs
	access    Access
	now       func() time.Time
	locMu     sync.RWMutex
	loc       *time.Location
	limits    Limits
	mu        sync.Mutex
	agent     Agent
	onRefused func(Task, string)
	early     map[string]string
	stop      context.CancelFunc
	wg        sync.WaitGroup
}

func New(q *db.Queries, r Runs, a Access, now func() time.Time, loc *time.Location) *Service {
	if loc == nil {
		loc = time.UTC
	}
	return &Service{q: q, runs: r, access: a, now: now, loc: loc, early: map[string]string{}}
}

func (s *Service) location() *time.Location {
	s.locMu.RLock()
	defer s.locMu.RUnlock()
	return s.loc
}

func (s *Service) SetLocation(ctx context.Context, loc *time.Location) error {
	if loc == nil {
		loc = time.UTC
	}
	s.locMu.Lock()
	s.loc = loc
	s.locMu.Unlock()
	rows, err := s.q.ListTasks(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	for _, r := range rows {
		if r.Enabled == 0 || r.Cron == "" {
			continue
		}
		if err := s.q.SetTaskNext(ctx, db.SetTaskNextParams{ID: r.ID, NextAt: s.nextAt(true, r.Cron, now)}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) SetAgent(a Agent) {
	s.mu.Lock()
	s.agent = a
	s.mu.Unlock()
}

// SetLimits is called once, before the first task is read.
func (s *Service) SetLimits(l Limits) { s.limits = l }

type recentKey struct{}

// WithRecent marks calls of an owner's session that signed in a moment ago.
func WithRecent(ctx context.Context) context.Context {
	return context.WithValue(ctx, recentKey{}, true)
}

// newLimits answers the limits to store, nil when they stay as they are.
func (s *Service) newLimits(ctx context.Context, by saver, id string, in Input) (*sendlimits.SendLimitSet, error) {
	if in.Limits == nil {
		return nil, nil
	}
	if !in.Limits.Valid() || s.limits == nil {
		return nil, ErrInvalid
	}
	var old sendlimits.SendLimitSet
	if id != "" {
		var err error
		if old, err = s.limits.Task(ctx, id); err != nil {
			return nil, ErrStorage
		}
	}
	if old.Equal(*in.Limits) {
		return nil, nil
	}
	if by != (saver{}) {
		return nil, ErrLimits
	}
	if recent, _ := ctx.Value(recentKey{}).(bool); !recent && old.Raises(*in.Limits) {
		return nil, ErrRecent
	}
	return in.Limits, nil
}

func (s *Service) withLimits(ctx context.Context, list []Task) ([]Task, error) {
	if s.limits == nil || len(list) == 0 {
		return list, nil
	}
	all, err := s.limits.Tasks(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	for i := range list {
		if l, ok := all[list[i].ID]; ok {
			list[i].Limits = &l
		}
	}
	return list, nil
}

func (s *Service) OnRefused(f func(t Task, reason string)) {
	s.mu.Lock()
	s.onRefused = f
	s.mu.Unlock()
}

func (s *Service) agentRunner() Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agent
}

func (s *Service) Validate(in Input) (Input, error) {
	in.Name = textcap.Line(in.Name, 120)
	if in.Name == "" {
		return in, ErrInvalid
	}
	switch in.Kind {
	case KindScript:
		slug, fn, err := skills.ParseRef(in.Ref)
		if err != nil {
			return in, ErrInvalid
		}
		in.Ref = slug + "#" + fn
		in.Prompt = ""
		if len(in.Params) > MaxParams || (len(in.Params) > 0 && !json.Valid(in.Params)) {
			return in, ErrInvalid
		}
	case KindAgent:
		in.Prompt = textcap.Clean(in.Prompt, MaxPrompt)
		if in.Prompt == "" {
			return in, ErrInvalid
		}
		in.Ref, in.Params = "", nil
	default:
		return in, ErrInvalid
	}
	if (in.Cron == "") == (in.Event == "") {
		return in, ErrInvalid
	}
	if in.Cron != "" {
		c, err := ParseCron(in.Cron)
		if err != nil {
			return in, err
		}
		in.Cron = c.String()
	}
	if in.Event != "" && !slices.Contains(Events, in.Event) {
		return in, ErrInvalid
	}
	if !deviceapi.ValidProfileUser(in.Profile) {
		return in, ErrInvalid
	}
	return in, nil
}

func (s *Service) nextAt(enabled bool, expr string, after time.Time) int64 {
	if !enabled || expr == "" {
		return 0
	}
	c, err := ParseCron(expr)
	if err != nil {
		return 0
	}
	t, ok := c.Next(after.In(s.location()))
	if !ok {
		return 0
	}
	return t.Unix()
}

// Maker is an agent that saves tasks through its tools: Key is its owner key (agent:builtin), Label its name, Connection the chat's agent connection.
type Maker struct {
	Key        string
	Label      string
	Connection string
}

func (m Maker) saver() saver {
	return saver{agent: m.Key, label: textcap.Line(m.Label, 120), connection: textcap.Line(m.Connection, 64)}
}

type saver struct{ token, agent, label, connection string }

func (s *Service) Create(ctx context.Context, by auth.Principal, in Input) (Task, error) {
	token, err := tokenOf(by)
	if err != nil {
		return Task{}, err
	}
	return s.create(ctx, saver{token: token}, in)
}

// AgentCreate saves a task an agent made, within MaxAgentTasks per agent and MinAgentGap between runs.
func (s *Service) AgentCreate(ctx context.Context, m Maker, in Input) (Task, error) {
	if m.Key == "" {
		return Task{}, ErrAgentDenied
	}
	n, err := s.q.CountAgentTasks(ctx, m.Key)
	if err != nil {
		return Task{}, ErrStorage
	}
	if n >= MaxAgentTasks {
		return Task{}, ErrTooMany
	}
	return s.create(ctx, m.saver(), in)
}

func (s *Service) create(ctx context.Context, by saver, in Input) (Task, error) {
	in, err := s.Validate(in)
	if err != nil {
		return Task{}, err
	}
	if err := s.allowed(ctx, by, in); err != nil {
		return Task{}, err
	}
	n, err := s.q.CountTasks(ctx)
	if err != nil {
		return Task{}, ErrStorage
	}
	if n >= MaxTasks {
		return Task{}, ErrTooMany
	}
	now := s.now()
	id := ids.New("task_")
	limits, err := s.newLimits(ctx, by, "", in)
	if err != nil {
		return Task{}, err
	}
	if limits != nil && s.limits.SetTask(ctx, id, *limits) != nil {
		return Task{}, ErrStorage
	}
	err = s.q.InsertTask(ctx, db.InsertTaskParams{
		ID: id, Name: in.Name, Kind: in.Kind, Enabled: b2i(in.Enabled), Cron: in.Cron, Event: in.Event, Ref: in.Ref,
		Params: string(in.Params), Prompt: in.Prompt, Profile: int64(in.Profile), Display: int64(in.Display),
		NextAt: s.nextAt(in.Enabled, in.Cron, now), CreatedAt: now.Unix(), UpdatedAt: now.Unix(), TokenID: by.token,
		Agent: by.agent, AgentLabel: by.label, AgentConnection: by.connection,
	})
	if err != nil {
		if limits != nil {
			_ = s.limits.SetTask(context.WithoutCancel(ctx), id, sendlimits.SendLimitSet{})
		}
		return Task{}, ErrStorage
	}
	return s.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, by auth.Principal, id string, in Input) (Task, error) {
	token, err := tokenOf(by)
	if err != nil {
		return Task{}, err
	}
	return s.update(ctx, saver{token: token}, id, in)
}

// AgentUpdate replaces a task the same agent made; another's task is ErrNotFound.
func (s *Service) AgentUpdate(ctx context.Context, m Maker, id string, in Input) (Task, error) {
	if _, err := s.AgentGet(ctx, m, id); err != nil {
		return Task{}, err
	}
	return s.update(ctx, m.saver(), id, in)
}

func (s *Service) update(ctx context.Context, by saver, id string, in Input) (Task, error) {
	in, err := s.Validate(in)
	if err != nil {
		return Task{}, err
	}
	if err := s.allowed(ctx, by, in); err != nil {
		return Task{}, err
	}
	limits, err := s.newLimits(ctx, by, id, in)
	if err != nil {
		return Task{}, err
	}
	if by == (saver{}) {
		old, err := s.Get(ctx, id)
		if err != nil {
			return Task{}, err
		}
		if old.Agent != "" && sameRun(old, in) {
			by = saver{agent: old.Agent, label: old.AgentLabel, connection: old.Connection}
		}
	}
	now := s.now()
	n, err := s.q.UpdateTask(ctx, db.UpdateTaskParams{
		ID: id, Name: in.Name, Kind: in.Kind, Enabled: b2i(in.Enabled), Cron: in.Cron, Event: in.Event, Ref: in.Ref,
		Params: string(in.Params), Prompt: in.Prompt, Profile: int64(in.Profile), Display: int64(in.Display),
		NextAt: s.nextAt(in.Enabled, in.Cron, now), UpdatedAt: now.Unix(), TokenID: by.token, Agent: by.agent, AgentLabel: by.label,
		AgentConnection: by.connection,
	})
	if err != nil {
		return Task{}, ErrStorage
	}
	if n == 0 {
		return Task{}, ErrNotFound
	}
	if limits != nil && s.limits.SetTask(ctx, id, *limits) != nil {
		return Task{}, ErrStorage
	}
	return s.Get(ctx, id)
}

// sameRun: the owner's edit leaves what the task runs as the agent wrote it, so the task stays the agent's.
func sameRun(old Task, in Input) bool {
	return old.Kind == in.Kind && old.Ref == in.Ref && old.Prompt == in.Prompt && compactJSON(old.Params) == compactJSON(in.Params)
}

func compactJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil || b.String() == "null" {
		return ""
	}
	return b.String()
}

// AgentGet returns a task the agent made; another's task is ErrNotFound.
func (s *Service) AgentGet(ctx context.Context, m Maker, id string) (Task, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if m.Key == "" || t.Agent != m.Key {
		return Task{}, ErrNotFound
	}
	return t, nil
}

func (s *Service) SetEnabled(ctx context.Context, by auth.Principal, id string, on bool) (Task, error) {
	token, err := tokenOf(by)
	if err != nil {
		return Task{}, err
	}
	t, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if on && token != "" {
		if _, err := s.caller(ctx, t, token); err != nil {
			return Task{}, err
		}
	}
	now := s.now()
	if _, err := s.q.SetTaskEnabled(ctx, db.SetTaskEnabledParams{ID: id, Enabled: b2i(on), NextAt: s.nextAt(on, t.Cron, now), UpdatedAt: now.Unix()}); err != nil {
		return Task{}, ErrStorage
	}
	return s.Get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	n, err := s.q.DeleteTask(ctx, id)
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNotFound
	}
	if s.limits != nil {
		_ = s.limits.TaskGone(context.WithoutCancel(ctx), id)
	}
	return nil
}

func (s *Service) Get(ctx context.Context, id string) (Task, error) {
	r, err := s.q.GetTask(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, ErrStorage
	}
	t := fromRow(r)
	if s.limits != nil {
		l, err := s.limits.Task(ctx, id)
		if err != nil {
			return Task{}, ErrStorage
		}
		if !l.Empty() {
			t.Limits = &l
		}
	}
	return t, nil
}

func (s *Service) List(ctx context.Context) ([]Task, error) {
	rows, err := s.q.ListTasks(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return s.withLimits(ctx, out)
}

func (s *Service) RunNow(ctx context.Context, by auth.Principal, id string) (Task, error) {
	token, err := tokenOf(by)
	if err != nil {
		return Task{}, err
	}
	t, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	caller, err := s.caller(ctx, t, token)
	if err != nil {
		return Task{}, err
	}
	if err := s.launch(ctx, t, caller); err != nil {
		return Task{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) busy(id string) bool {
	if s.runs == nil {
		return false
	}
	running, queued := s.runs.Active()
	for _, r := range slices.Concat(running, queued) {
		if r.TaskID == id {
			return true
		}
	}
	return false
}

func (s *Service) trigger(ctx context.Context, t Task) error {
	caller, err := s.caller(ctx, t, "")
	if ame, ok := errors.AsType[*skills.AppMissingError](err); ok {
		status := StatusAppMissing
		if ame.Paused || ame.Held {
			status = StatusPaused
		}
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: s.now().Unix(), LastStatus: status, LastRunID: t.LastRunID})
		return err
	}
	if err == nil && t.Kind == KindScript && s.access.Skills != nil {
		if ame, ok := errors.AsType[*skills.AppMissingError](s.access.Skills.Ready(ctx, caller, t.Ref)); ok {
			status := StatusAppMissing
			if ame.Paused || ame.Held {
				status = StatusPaused
			}
			_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: s.now().Unix(), LastStatus: status, LastRunID: t.LastRunID})
			return ame
		}
	}
	if err == nil && s.edited(t) {
		return s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: s.now().Unix(), LastStatus: StatusEditing, LastRunID: t.LastRunID})
	}
	if err != nil {
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: s.now().Unix(), LastStatus: runs.StatusFailed})
		s.mu.Lock()
		f := s.onRefused
		s.mu.Unlock()
		if f != nil {
			f(t, refusal(err))
		}
		return err
	}
	return s.launch(ctx, t, caller)
}

// edited says whether the skill a task runs is being edited; a task the agent repairs waits for that instead.
func (s *Service) edited(t Task) bool {
	if t.Kind != KindScript || s.access.Skills == nil || t.LastStatus == StatusRepairing {
		return false
	}
	slug, _, err := skills.ParseRef(t.Ref)
	if err != nil {
		return false
	}
	_, held := s.access.Skills.EditedBy(slug)
	return held
}

func (s *Service) launch(ctx context.Context, t Task, caller skills.Caller) error {
	now := s.now().Unix()
	if t.LastStatus == StatusRepairing || t.LastStatus == StatusWaiting && now-t.LastAt < int64(maxWaiting/time.Second) {
		return nil
	}
	if s.busy(t.ID) {
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: now, LastStatus: StatusSkipped, LastRunID: t.LastRunID})
		return nil
	}
	var runID string
	var err error
	switch t.Kind {
	case KindScript:
		var r runs.SkillRun
		r, err = s.runs.Submit(ctx, runs.Request{
			Ref: t.Ref, Params: t.Params, Caller: caller, CallerLabel: t.Name,
			TaskID: t.ID, Profile: t.Profile, Display: t.Display,
		})
		runID = r.ID
	case KindAgent:
		a := s.agentRunner()
		if a == nil {
			err = ErrUnavailable
			break
		}
		runID, err = a.RunTask(ctx, t, caller.ID == t.ID)
	}
	if err != nil {
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: now, LastStatus: StatusSkipped, LastRunID: t.LastRunID})
		return err
	}
	status := StatusStarted
	s.mu.Lock()
	if st, ok := s.early[runID]; ok {
		status = st
		delete(s.early, runID)
	}
	s.mu.Unlock()
	_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: now, LastStatus: status, LastRunID: runID})
	return nil
}

func (s *Service) Report(ctx context.Context, taskID, runID, status string) {
	if taskID == "" {
		return
	}
	t, err := s.Get(ctx, taskID)
	if err != nil {
		return
	}
	if t.LastRunID != runID {
		s.mu.Lock()
		if len(s.early) >= maxEarly {
			clear(s.early)
		}
		s.early[runID] = status
		s.mu.Unlock()
		return
	}
	_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: taskID, LastAt: t.LastAt, LastStatus: status, LastRunID: runID})
}

func (s *Service) Tick(ctx context.Context) int {
	now := s.now()
	due, err := s.q.DueTasks(ctx, now.Unix())
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range due {
		t := fromRow(r)
		_ = s.q.SetTaskNext(ctx, db.SetTaskNextParams{ID: t.ID, NextAt: s.nextAt(true, t.Cron, now)})
		if s.trigger(ctx, t) == nil {
			n++
		}
	}
	return n
}

func (s *Service) Fire(ctx context.Context, event string) int {
	if !slices.Contains(Events, event) {
		return 0
	}
	rows, err := s.q.TasksByEvent(ctx, event)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rows {
		if s.trigger(ctx, fromRow(r)) == nil {
			n++
		}
	}
	return n
}

func (s *Service) Start(ctx context.Context, every time.Duration) {
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	s.stop = stop
	s.wg.Go(func() {
		tk := time.NewTicker(every)
		defer tk.Stop()
		for {
			select {
			case <-base.Done():
				return
			case <-tk.C:
				s.Tick(base)
			}
		}
	})
}

func (s *Service) Close() error {
	if s.stop != nil {
		s.stop()
		s.wg.Wait()
	}
	return nil
}

func (s *Service) Upcoming(ctx context.Context, limit int) []Task {
	rows, err := s.q.UpcomingTasks(ctx, int64(limit))
	if err != nil {
		return nil
	}
	out := make([]Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out
}

func fromRow(r db.Task) Task {
	t := Task{
		ID: r.ID, Name: r.Name, Kind: r.Kind, Enabled: r.Enabled != 0, Cron: r.Cron, Event: r.Event, Ref: r.Ref, Prompt: r.Prompt,
		Profile: int(r.Profile), Display: int(r.Display), NextAt: r.NextAt, LastAt: r.LastAt, LastStatus: r.LastStatus, LastRunID: r.LastRunID, TokenID: r.TokenID,
		Agent: r.Agent, AgentLabel: r.AgentLabel, Connection: r.AgentConnection,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.Params != "" {
		t.Params = json.RawMessage(r.Params)
	}
	return t
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Continued moves a task from the run that waited for the owner to the one that goes on.
func (s *Service) Continued(ctx context.Context, taskID, runID, next string) {
	t, err := s.Get(ctx, taskID)
	if err != nil || t.LastRunID != runID {
		return
	}
	status := StatusStarted
	s.mu.Lock()
	if st, ok := s.early[next]; ok {
		status = st
		delete(s.early, next)
	}
	s.mu.Unlock()
	_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: taskID, LastAt: t.LastAt, LastStatus: status, LastRunID: next})
}

// CallerOf is who a run of the task runs as now, with the rights that are left.
func (s *Service) CallerOf(ctx context.Context, taskID, callerID string) (skills.Caller, error) {
	t, err := s.Get(ctx, taskID)
	if err != nil {
		return skills.Caller{}, err
	}
	if callerID == t.ID || callerID == t.TokenID {
		callerID = ""
	}
	return s.caller(ctx, t, callerID)
}

// Repairing pauses a task while the agent repairs its failed run; launches are skipped until Repaired.
func (s *Service) Repairing(ctx context.Context, taskID, runID string) {
	if t, err := s.Get(ctx, taskID); err == nil && t.LastRunID == runID {
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: taskID, LastAt: t.LastAt, LastStatus: StatusRepairing, LastRunID: runID})
	}
}

func (s *Service) Repaired(ctx context.Context, taskID, runID, resumed, status string) {
	t, err := s.Get(ctx, taskID)
	if err != nil || t.LastRunID != runID || t.LastStatus != StatusRepairing {
		return
	}
	if resumed == "" {
		resumed = runID
	}
	_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: taskID, LastAt: t.LastAt, LastStatus: status, LastRunID: resumed})
}

// OfSkill lists the tasks that run a function of the skill slug.
func (s *Service) OfSkill(ctx context.Context, slug string) ([]Task, error) {
	rows, err := s.q.TasksBySkill(ctx, slug)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

// DeleteSkill deletes every task of the skill slug (Delete integration).
func (s *Service) DeleteSkill(ctx context.Context, slug string) error {
	list, err := s.OfSkill(ctx, slug)
	if err != nil {
		return err
	}
	for _, t := range list {
		if err := s.Delete(ctx, t.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}
