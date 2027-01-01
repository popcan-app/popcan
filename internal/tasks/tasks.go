package tasks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/workspace"
)

var (
	ErrNotFound    = errors.New("tasks: not found")
	ErrInvalid     = errors.New("tasks: invalid task")
	ErrTooMany     = errors.New("tasks: too many tasks")
	ErrUnavailable = errors.New("tasks: agent tasks are unavailable")
	ErrStorage     = errors.New("tasks: storage failure")
	// ErrBusy: the agent cannot start one more chat now, and can later.
	ErrBusy    = errors.New("tasks: the agent is busy")
	ErrOwned   = errors.New("tasks: a skill declares this task; change it in the skill, or turn it off")
	ErrByEvent = errors.New("tasks: a hook of a skill runs only when its event comes")
	ErrFile    = errors.New("tasks: the file of this task changed, open the task again")
	ErrCron    = schedule.ErrCron
	// ErrLimits: only the owner sets, raises or drops the sending limits of a task.
	ErrLimits = errors.New("tasks: only the owner changes a task's sending limits")
	// ErrRecent: the owner has to sign in again before they raise a sending limit.
	ErrRecent   = errors.New("tasks: raising a sending limit needs a recent sign-in")
	ErrTooOften = errors.New("tasks: an agent's schedule may not run more often than every 15 minutes")
	// ErrPromptTooOften: a prompt task repeats at most every 15 minutes, whoever makes it.
	ErrPromptTooOften = errors.New("tasks: a prompt task may not repeat more often than every 15 minutes")
)

const (
	KindScript = "script"
	KindAgent  = "agent"

	MaxTasks     = 500
	MaxPrompt    = workspace.MaxTaskPrompt
	MaxCronLen   = schedule.MaxCronLen
	MaxParams    = 16 << 10
	MaxScheduled = 5
	// MaxEveryPerTick: tasks with every that are late by more than everyLate start in the order of their phase, a few on each tick.
	MaxEveryPerTick = 4
	everyLate       = time.Minute
	// BusyRetry: a scheduled prompt that found every place for a chat taken tries again this much later, never past its next time.
	BusyRetry = time.Minute

	MaxAgentTasks = 20
	MinAgentGap   = schedule.MinAgentGap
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
	// StatusNoAccess: a setting keeps the events of this hook from skills and agents.
	StatusNoAccess = "no-access"
	// StatusQueueFull: too many events wait for this task, so one was dropped.
	StatusQueueFull = "queue-full"
	// StatusLoop: the runs of this hook seemed to cause their own events, so it rests for a while.
	StatusLoop = "loop"
	// StatusBadFile: the task's file cannot be read, so the task is off.
	StatusBadFile = "bad-file"
	// StatusNotAllowed: whoever changed the task's file may not have this run, so the task is off.
	StatusNotAllowed = "not-allowed"
)

// Cron is the schedule of a task.
type Cron = schedule.Cron

func ParseCron(expr string) (Cron, error) { return schedule.ParseCron(expr) }

var Events = workspace.TaskEvents

type Task struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Kind       string          `json:"kind" enum:"script,agent"`
	Enabled    bool            `json:"enabled"`
	Cron       string          `json:"cron,omitempty"`
	Every      string          `json:"every,omitempty" doc:"A period with a phase of the task's own, like 30m, hourly, daily around 07:00 or daily window service"`
	Event      string          `json:"event,omitempty"`
	Hook       *hooks.Filter   `json:"hook,omitempty" doc:"The events that start the task, narrowed to what it may read"`
	Ref        string          `json:"ref,omitempty"`
	Params     json.RawMessage `json:"params,omitempty"`
	Prompt     string          `json:"prompt,omitempty"`
	Model      string          `json:"model,omitempty" doc:"The model role of a prompt: empty for the agent's model, or fast"`
	Source     string          `json:"source,omitempty" doc:"Where the task is kept: skill:<slug> for a hook a skill declares, file:<slug> for a prompt in tasks/<slug>/TASK.md"`
	RestUntil  int64           `json:"restUntil,omitempty" doc:"The hook seemed to cause its own events and takes none until then"`
	Profile    int             `json:"profile"`
	Display    int             `json:"display"`
	LeaveOpen  bool            `json:"leaveOpen,omitempty" doc:"The apps the task opened stay open when it is over"`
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

	// Outside is the kind of event or caller from outside that had a say in the chat which wrote the task.
	Outside string `json:"-"`
	// Fired is the event that starts this run.
	Fired *hooks.Event `json:"-"`
	// ByHand says that somebody started this run now.
	ByHand bool `json:"-"`
	key    string
	Limits *sendlimits.SendLimitSet `json:"sendLimits,omitempty" doc:"The owner's limits on the SMS and mail this task sends without asking; missing means only the server's limits"`
}

type Input struct {
	Name    string          `json:"name" minLength:"1" maxLength:"120"`
	Kind    string          `json:"kind" enum:"script,agent"`
	Enabled bool            `json:"enabled"`
	Cron    string          `json:"cron,omitempty" maxLength:"120"`
	Every   string          `json:"every,omitempty" maxLength:"40" doc:"10m, 15m, 30m, hourly, 2h, 6h, daily or weekly; daily and weekly take around HH:MM (weekly also a day: around mon 07:00) or window service. Prompts run at most every 15 minutes"`
	Event   string          `json:"event,omitempty" maxLength:"40"`
	Hook    *hooks.Filter   `json:"hook,omitempty"`
	Ref     string          `json:"ref,omitempty" maxLength:"130"`
	Params  json.RawMessage `json:"params,omitempty"`
	Prompt  string          `json:"prompt,omitempty" maxLength:"4000"`
	Model   string          `json:"model,omitempty" enum:"agent,fast"`
	Profile int             `json:"profile,omitempty" minimum:"0" maximum:"999"`
	Display int             `json:"display,omitempty" minimum:"0" maximum:"64"`
	// LeaveOpen keeps the apps the task opened; without it they are closed when it is over.
	LeaveOpen bool `json:"leaveOpen,omitempty" doc:"Keep the apps the task opens open when it is over, for a task whose purpose that is. Off by default: they are closed"`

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
	q           *db.Queries
	runs        Runs
	access      Access
	now         func() time.Time
	locMu       sync.RWMutex
	rescheduled atomic.Pointer[func(context.Context)]
	loc         *time.Location
	limits      Limits
	mu          sync.Mutex
	agent       Agent
	onRefused   func(Task, string)
	onStarted   func()
	early       map[string]string
	onEvent     func(Task, Notice)
	onDeleted   func(ctx context.Context, id string)
	ended       map[string]time.Time
	readable    func(ctx context.Context, kind, id, app string) bool
	held        func() bool
	window      schedule.Window
	seedOnce    sync.Once
	seed        string
	files       Files
	filesMu     sync.Mutex
	pumpMu      sync.Mutex
	wake        chan struct{}
	boot        int64
	stop        context.CancelFunc
	wg          sync.WaitGroup
}

func New(q *db.Queries, r Runs, a Access, now func() time.Time, loc *time.Location) *Service {
	if loc == nil {
		loc = time.UTC
	}
	return &Service{q: q, runs: r, access: a, now: now, loc: loc, early: map[string]string{}, ended: map[string]time.Time{}, wake: make(chan struct{}, 1), boot: now().Unix()}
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
		if r.Enabled == 0 || r.Cron == "" && r.Every == "" || r.Every != "" && r.NextAt > 0 && r.NextAt <= now.Unix() {
			continue
		}
		if err := s.q.SetTaskNext(ctx, db.SetTaskNextParams{ID: r.ID, NextAt: s.nextAt(true, r.Cron, r.Every, r.ID, now)}); err != nil {
			return err
		}
	}
	if f := s.rescheduled.Load(); f != nil {
		(*f)(ctx)
	}
	return nil
}

// OnRescheduled runs after SetLocation recomputed the schedule, for whoever brought times forward on its own.
func (s *Service) OnRescheduled(f func(context.Context)) { s.rescheduled.Store(&f) }

func (s *Service) SetAgent(a Agent) {
	s.mu.Lock()
	s.agent = a
	s.mu.Unlock()
}

// SetWindow is called once, before SetLocation: the service window tasks with "window service" run in.
func (s *Service) SetWindow(w schedule.Window) { s.window = w }

func (s *Service) scheduleSeed() string {
	s.seedOnce.Do(func() {
		if seed, err := s.q.ScheduleSeed(context.Background()); err == nil {
			s.seed = seed
		}
	})
	return s.seed
}

// SetHeld is called once, before Start. While held says so, scheduled tasks and events wait.
func (s *Service) SetHeld(held func() bool) { s.held = held }

func (s *Service) holding() bool { return s.held != nil && s.held() }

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
		in.Prompt, in.Model = "", ""
		if len(in.Params) > MaxParams || (len(in.Params) > 0 && !json.Valid(in.Params)) {
			return in, ErrInvalid
		}
	case KindAgent:
		in.Prompt = strings.TrimSpace(textcap.Clean(in.Prompt, MaxPrompt))
		if in.Prompt == "" {
			return in, ErrInvalid
		}
		if in.Model == workspace.TaskModels[0] {
			in.Model = ""
		}
		if in.Model != "" && !slices.Contains(workspace.TaskModels, in.Model) {
			return in, ErrInvalid
		}
		in.Ref, in.Params = "", nil
	default:
		return in, ErrInvalid
	}
	starts := 0
	for _, on := range []bool{in.Cron != "", in.Every != "", in.Event != "", in.Hook != nil} {
		if on {
			starts++
		}
	}
	if starts > 1 || starts == 0 && in.Kind == KindScript {
		return in, ErrInvalid
	}
	if in.Hook != nil {
		f, err := in.Hook.Valid()
		if err != nil {
			return in, err
		}
		in.Hook = &f
	}
	if in.Cron != "" {
		c, err := ParseCron(in.Cron)
		if err != nil {
			return in, err
		}
		in.Cron = c.String()
	}
	if in.Every != "" {
		e, err := schedule.ParseEvery(in.Every)
		if err != nil {
			return in, ErrInvalid
		}
		if in.Kind == KindAgent && e.Gap() < MinAgentGap {
			return in, ErrPromptTooOften
		}
		in.Every = e.String()
	}
	if in.Event != "" && !slices.Contains(Events, in.Event) {
		return in, ErrInvalid
	}
	if !deviceapi.ValidProfileUser(in.Profile) {
		return in, ErrInvalid
	}
	return in, nil
}

func (s *Service) nextAt(enabled bool, expr, every, id string, after time.Time) int64 {
	if !enabled {
		return 0
	}
	if every != "" {
		e, err := schedule.ParseEvery(every)
		if err != nil {
			return 0
		}
		return e.Next(after.In(s.location()), s.scheduleSeed(), id, s.window).Unix()
	}
	if expr == "" {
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
	Outside    string
}

func (m Maker) saver() saver {
	return saver{agent: m.Key, label: textcap.Line(m.Label, 120), connection: textcap.Line(m.Connection, 64), outside: textcap.Line(m.Outside, 40)}
}

type saver struct{ token, agent, label, connection, outside string }

func (s *Service) Create(ctx context.Context, by auth.Principal, in Input) (Task, error) {
	token, err := tokenOf(by)
	if err != nil {
		return Task{}, err
	}
	return s.create(ctx, saver{token: token}, in)
}

// AgentCreate saves a task an agent made, within MaxAgentTasks per agent and MinAgentGap between runs.
func (s *Service) AgentCreate(ctx context.Context, m Maker, in Input) (Task, error) {
	// An agent asks for a hook with a file, which the owner reads with its filter.
	if m.Key == "" || in.Hook != nil {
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
	if in.Kind != KindAgent || s.files == nil {
		return s.insert(ctx, by, in, "", "")
	}
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	slug, key, err := s.writeFile(Task{}, &in, by)
	if err != nil {
		return Task{}, err
	}
	t, err := s.insert(ctx, by, in, SourceFile+slug, key)
	if err != nil {
		_ = s.dropFile(Task{Source: SourceFile + slug, key: key})
	}
	return t, err
}

func (s *Service) insert(ctx context.Context, by saver, in Input, source, key string) (Task, error) {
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
		NextAt: s.nextAt(in.Enabled, in.Cron, in.Every, id, now), CreatedAt: now.Unix(), UpdatedAt: now.Unix(), TokenID: by.token,
		Agent: by.agent, AgentLabel: by.label, AgentConnection: by.connection, Hook: hookText(in.Hook), Model: in.Model, Source: source, SourceKey: key,
		Every: in.Every, Outside: by.outside, LeaveOpen: b2i(in.LeaveOpen),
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
	if in.Hook != nil {
		return Task{}, ErrAgentDenied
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
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	old, err := s.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if strings.HasPrefix(old.Source, SourceSkill) {
		return Task{}, ErrOwned
	}
	limits, err := s.newLimits(ctx, by, id, in)
	if err != nil {
		return Task{}, err
	}
	if by == (saver{}) && old.Agent != "" && sameRun(old, in) {
		by = old.maker()
	}
	if by.outside == "" && sameRun(old, in) {
		by.outside = old.Outside
	}
	source, key := "", ""
	if s.files != nil {
		if in.Kind == KindAgent {
			slug, k, err := s.writeFile(old, &in, by)
			if err != nil {
				return Task{}, err
			}
			source, key = SourceFile+slug, k
		} else if err := s.dropFile(old); err != nil {
			return Task{}, err
		}
	}
	t, err := s.replace(ctx, by, old, in, source, key)
	if err != nil || limits == nil {
		return t, err
	}
	if s.limits.SetTask(ctx, id, *limits) != nil {
		return Task{}, ErrStorage
	}
	return s.Get(ctx, id)
}

func (s *Service) replace(ctx context.Context, by saver, old Task, in Input, source, key string) (Task, error) {
	now, id := s.now(), old.ID
	n, err := s.q.UpdateTask(ctx, db.UpdateTaskParams{
		ID: id, Name: in.Name, Kind: in.Kind, Enabled: b2i(in.Enabled), Cron: in.Cron, Event: in.Event, Ref: in.Ref,
		Params: string(in.Params), Prompt: in.Prompt, Profile: int64(in.Profile), Display: int64(in.Display),
		NextAt: s.nextAt(in.Enabled, in.Cron, in.Every, id, now), UpdatedAt: now.Unix(), TokenID: by.token, Agent: by.agent, AgentLabel: by.label,
		AgentConnection: by.connection, Hook: hookText(in.Hook), Model: in.Model, Every: in.Every, Outside: by.outside, LeaveOpen: b2i(in.LeaveOpen),
	})
	if err != nil {
		return Task{}, ErrStorage
	}
	if n == 0 {
		return Task{}, ErrNotFound
	}
	if err := s.q.SetTaskSource(ctx, db.SetTaskSourceParams{Source: source, SourceKey: key, ID: id}); err != nil {
		return Task{}, ErrStorage
	}
	if !in.Enabled || hookText(old.Hook) != hookText(in.Hook) {
		_ = s.q.DropTaskEvents(ctx, id)
	}
	_ = s.q.SetTaskRest(ctx, db.SetTaskRestParams{ID: id})
	if old.Kind != in.Kind || old.Ref != in.Ref {
		_ = s.q.DeleteTaskSnapshots(ctx, id)
	}
	return s.Get(ctx, id)
}

// sameRun: the owner's edit leaves what the task runs as the agent wrote it, so the task stays the agent's.
func sameRun(old Task, in Input) bool {
	return old.Kind == in.Kind && hookText(old.Hook) == hookText(in.Hook) && old.Ref == in.Ref && old.Prompt == in.Prompt && compactJSON(old.Params) == compactJSON(in.Params)
}

// sameStart: nothing changed in when the task runs, on which model and in which profile.
func sameStart(old Task, in Input) bool {
	return old.Cron == in.Cron && old.Every == in.Every && old.Event == in.Event && old.Model == in.Model && old.Profile == in.Profile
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
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	if s.files != nil && t.Kind == KindAgent && t.Enabled != on {
		in := t.input()
		in.Enabled = on
		slug, key, err := s.writeFile(t, &in, t.maker())
		if err != nil {
			return Task{}, err
		}
		if err := s.q.SetTaskSource(ctx, db.SetTaskSourceParams{Source: SourceFile + slug, SourceKey: key, ID: id}); err != nil {
			return Task{}, ErrStorage
		}
	}
	if !on {
		_ = s.q.DropTaskEvents(ctx, id)
	}
	now := s.now()
	if _, err := s.q.SetTaskEnabled(ctx, db.SetTaskEnabledParams{ID: id, Enabled: b2i(on), NextAt: s.nextAt(on, t.Cron, t.Every, t.ID, now), UpdatedAt: now.Unix()}); err != nil {
		return Task{}, ErrStorage
	}
	return s.Get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	t, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if strings.HasPrefix(t.Source, SourceSkill) {
		return ErrOwned
	}
	if err := s.dropFile(t); err != nil {
		return err
	}
	return s.remove(ctx, id)
}

// OnDeleted is told when a task is gone, to clean up what it kept.
func (s *Service) OnDeleted(f func(ctx context.Context, id string)) { s.onDeleted = f }

func (s *Service) remove(ctx context.Context, id string) error {
	n, err := s.q.DeleteTask(ctx, id)
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNotFound
	}
	_ = s.q.DeleteTaskSnapshots(ctx, id)
	if s.onDeleted != nil {
		s.onDeleted(ctx, id)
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
	if t.Kind == KindScript && t.Hook != nil {
		return Task{}, ErrByEvent
	}
	caller, err := s.caller(ctx, t, token)
	if err != nil {
		return Task{}, err
	}
	t.ByHand = true
	if _, err := s.launch(ctx, t, caller); err != nil {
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

// OnStarted hears of every task that started by itself, not of the ones the owner runs.
func (s *Service) OnStarted(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onStarted = f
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
	if err == nil {
		err = s.hookAllowed(ctx, t, caller)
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
	started, err := s.launch(ctx, t, caller)
	if started {
		s.mu.Lock()
		f := s.onStarted
		s.mu.Unlock()
		if f != nil {
			f()
		}
	}
	return err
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

// launch says whether something was started: a task at work is skipped and that is no error.
func (s *Service) launch(ctx context.Context, t Task, caller skills.Caller) (started bool, err error) {
	now := s.now().Unix()
	if t.LastStatus == StatusRepairing || t.LastStatus == StatusWaiting && now-t.LastAt < int64(maxWaiting/time.Second) {
		return false, nil
	}
	if s.busy(t.ID) {
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: now, LastStatus: StatusSkipped, LastRunID: t.LastRunID})
		return false, nil
	}
	var runID string
	switch t.Kind {
	case KindScript:
		var r runs.SkillRun
		r, err = s.runs.Submit(ctx, runs.Request{
			Ref: t.Ref, Params: withEvent(t.Params, t.Fired), Event: eventKind(t.Fired), Caller: caller, CallerLabel: t.Name,
			TaskID: t.ID, Profile: t.Profile, Display: t.Display, ByHand: t.ByHand,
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
		return false, err
	}
	status := StatusStarted
	s.mu.Lock()
	if st, ok := s.early[runID]; ok {
		status = st
		delete(s.early, runID)
	}
	s.mu.Unlock()
	_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: now, LastStatus: status, LastRunID: runID})
	return true, nil
}

func (s *Service) Report(ctx context.Context, taskID, runID, status string) {
	if taskID == "" {
		return
	}
	if status != runs.StatusWaiting {
		s.mu.Lock()
		s.ended[taskID] = s.now()
		s.mu.Unlock()
	}
	defer s.kick()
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
	if s.holding() {
		return 0
	}
	now := s.now()
	due, err := s.q.DueTasks(ctx, now.Unix())
	if err != nil {
		return 0
	}
	late, err := s.q.DueEveryTasks(ctx, db.DueEveryTasksParams{From: 0, To: now.Add(-everyLate).Unix(), Limit: MaxEveryPerTick})
	if err != nil {
		return 0
	}
	fresh, err := s.q.DueEveryTasks(ctx, db.DueEveryTasksParams{From: now.Add(-everyLate).Unix(), To: now.Unix(), Limit: MaxTasks})
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range slices.Concat(late, fresh, due) {
		t := fromRow(r)
		next := s.nextAt(true, t.Cron, t.Every, t.ID, now)
		_ = s.q.SetTaskNext(ctx, db.SetTaskNextParams{ID: t.ID, NextAt: next})
		switch err := s.trigger(ctx, t); {
		case err == nil:
			n++
		case errors.Is(err, ErrBusy):
			if retry := now.Add(BusyRetry).Unix(); next == 0 || retry < next {
				_ = s.q.SetTaskNext(ctx, db.SetTaskNextParams{ID: t.ID, NextAt: retry})
			}
		}
	}
	s.Pump(ctx)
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
	// A repair does not outlive the server, and a task that waits for one would never run again.
	_ = s.q.EndTaskRepairs(ctx)
	s.wg.Go(func() {
		tk := time.NewTicker(every)
		defer tk.Stop()
		for {
			select {
			case <-base.Done():
				return
			case <-tk.C:
				s.Tick(base)
			case <-s.wake:
				select {
				case <-base.Done():
					return
				case <-time.After(kickDelay):
				}
				s.Pump(base)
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
		ID: r.ID, Name: r.Name, Kind: r.Kind, Enabled: r.Enabled != 0, Cron: r.Cron, Every: r.Every, Event: r.Event, Ref: r.Ref, Prompt: r.Prompt,
		Profile: int(r.Profile), Display: int(r.Display), NextAt: r.NextAt, LastAt: r.LastAt, LastStatus: r.LastStatus, LastRunID: r.LastRunID, TokenID: r.TokenID,
		Agent: r.Agent, AgentLabel: r.AgentLabel, Connection: r.AgentConnection,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Model: r.Model, Source: r.Source, RestUntil: r.RestUntil, key: r.SourceKey, Outside: r.Outside,
		LeaveOpen: r.LeaveOpen != 0,
	}
	if r.Params != "" {
		t.Params = json.RawMessage(r.Params)
	}
	if f, ok := hooks.Parse(r.Hook); ok {
		t.Hook = &f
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
		if err := s.remove(ctx, t.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// Seed is the server's own seed of spread-out times, the same for every restart.
func (s *Service) Seed() string { return s.scheduleSeed() }

// RetryAt brings the next run of a scheduled task forward to at; a task without a schedule, or switched off, is not tried again.
func (s *Service) RetryAt(ctx context.Context, id string, at time.Time) bool {
	t, err := s.Get(ctx, id)
	if err != nil || !t.Enabled || t.Cron == "" && t.Every == "" {
		return false
	}
	if t.NextAt == 0 || at.Unix() < t.NextAt {
		if err := s.q.SetTaskNext(ctx, db.SetTaskNextParams{ID: id, NextAt: at.Unix()}); err != nil {
			return false
		}
	}
	return true
}

// Outside is who from outside had a say in what a task runs, or nothing.
func (s *Service) Outside(ctx context.Context, id string) (string, error) {
	t, err := s.Get(ctx, id)
	return t.Outside, err
}
