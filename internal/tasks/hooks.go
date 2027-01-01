package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// SourceSkill and SourceFile start the source of a task that a skill or a file of the workspace holds.
	SourceSkill = "skill:"
	SourceFile  = "file:"

	MaxQueuedEvents = 20
	MaxHourScript   = 30
	MaxHourPrompt   = 6
	MaxHourAll      = 200
	// The caps of a day end a loop that is too slow for MaxChain.
	MaxDayScript = 200
	MaxDayPrompt = 40
	// MaxChain is how many runs in a row may each bring the next event before a hook rests for LoopRest.
	MaxChain = 8
	LoopRest = time.Hour

	// An event that started while its hook's run went, or this soon after, may be of its own making.
	chainGap    = 10 * time.Second
	day         = 24 * time.Hour
	eventFresh  = 6 * time.Hour
	eventExpiry = day
	eventKeep   = 30 * 24 * time.Hour
	agentRun    = 2 * time.Hour
	kickDelay   = 500 * time.Millisecond

	stateQueued = "queued"
)

// Notice is what is told about a hook: its kind of event and what came of it, never what the event says.
type Notice struct {
	Kind string
	What string
}

const (
	NoticeStarted = "started"
	NoticeLoop    = StatusLoop
	NoticeFull    = StatusQueueFull
)

// OnEvent is told when an event started a task, or could not.
func (s *Service) OnEvent(f func(Task, Notice)) {
	s.mu.Lock()
	s.onEvent = f
	s.mu.Unlock()
}

func (s *Service) tell(t Task, kind, what string) {
	s.mu.Lock()
	f := s.onEvent
	s.mu.Unlock()
	if f != nil {
		f(t, Notice{Kind: kind, What: what})
	}
}

func hookText(f *hooks.Filter) string {
	if f == nil {
		return ""
	}
	return f.Key()
}

func eventKind(e *hooks.Event) string {
	if e == nil {
		return ""
	}
	return e.Kind
}

func withEvent(params json.RawMessage, e *hooks.Event) json.RawMessage {
	if e == nil {
		return params
	}
	m := map[string]json.RawMessage{}
	if len(params) > 0 && json.Unmarshal(params, &m) != nil || m == nil {
		m = map[string]json.RawMessage{}
	}
	m["event"], _ = json.Marshal(e)
	out, _ := json.Marshal(m)
	return out
}

// HasHook says whether an enabled task waits for a kind of event.
func (s *Service) HasHook(ctx context.Context, kind string) bool {
	rows, err := s.q.TasksWithHook(ctx)
	return err == nil && slices.ContainsFunc(rows, func(r db.Task) bool {
		f, ok := hooks.Parse(r.Hook)
		return ok && f.On == kind
	})
}

// chain counts the runs that led to an event that comes now. A run of another hook may have caused it too: two hooks can
// feed each other.
func (s *Service) chain(ctx context.Context, all []Task) int64 {
	chain := int64(0)
	for _, t := range all {
		s.mu.Lock()
		ended, ok := s.ended[t.ID]
		s.mu.Unlock()
		if !s.working(t) && (!ok || s.now().Sub(ended) > chainGap) {
			continue
		}
		if last, err := s.q.LastStartedTaskEvent(ctx, t.ID); err == nil {
			chain = max(chain, last.Chain+1)
		}
	}
	return chain
}

// SetReadable tells whether the owner's settings still let skills and agents read an event, by its kind, its id and the app
// it came from.
func (s *Service) SetReadable(f func(ctx context.Context, kind, id, app string) bool) { s.readable = f }

func (s *Service) note(ctx context.Context, t Task, status string) {
	if s.working(t) {
		return
	}
	_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{ID: t.ID, LastAt: s.now().Unix(), LastStatus: status, LastRunID: t.LastRunID})
}

// Event queues an event for every hook whose filter lets it through and answers how many took it. Each task takes one
// event once, also after a restart. readable is false while a setting of the owner keeps such content from skills.
func (s *Service) Event(ctx context.Context, e hooks.Event, readable bool) int {
	now := s.now()
	if e.ID == "" || now.Sub(time.UnixMilli(e.At)) > eventFresh {
		return 0
	}
	rows, err := s.q.TasksWithHook(ctx)
	if err != nil {
		return 0
	}
	payload, _ := json.Marshal(e)
	all := make([]Task, 0, len(rows))
	for _, r := range rows {
		all = append(all, fromRow(r))
	}
	n, chain := 0, int64(-1)
	for _, t := range all {
		if t.Hook == nil || !t.Hook.Match(e) || t.RestUntil > now.Unix() {
			continue
		}
		if !readable {
			s.note(ctx, t, StatusNoAccess)
			continue
		}
		if waiting, err := s.q.CountQueuedTaskEvents(ctx, t.ID); err != nil || waiting >= MaxQueuedEvents {
			s.note(ctx, t, StatusQueueFull)
			s.tell(t, e.Kind, NoticeFull)
			continue
		}
		if chain < 0 {
			chain = s.chain(ctx, all)
		}
		id := e.Kind + ":" + e.ID
		added, err := s.q.AddTaskEvent(ctx, db.AddTaskEventParams{TaskID: t.ID, EventID: id, Kind: e.Kind, State: stateQueued, Payload: string(payload), Chain: chain, At: now.Unix()})
		if err != nil || added == 0 {
			continue
		}
		if chain >= MaxChain {
			_ = s.q.DropTaskEvents(ctx, t.ID)
			_ = s.q.SetTaskRest(ctx, db.SetTaskRestParams{RestUntil: now.Add(LoopRest).Unix(), ID: t.ID})
			s.note(ctx, t, StatusLoop)
			s.tell(t, e.Kind, NoticeLoop)
			continue
		}
		n++
	}
	if n > 0 {
		s.kick()
	}
	return n
}

func (s *Service) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// working says whether a run of the task goes on or waits for somebody.
func (s *Service) working(t Task) bool {
	now := s.now().Unix()
	switch t.LastStatus {
	case StatusRepairing:
		return true
	case StatusWaiting:
		return now-t.LastAt < int64(maxWaiting/time.Second)
	case StatusStarted:
		if t.Kind == KindAgent && t.LastAt >= s.boot && now-t.LastAt < int64(agentRun/time.Second) {
			return true
		}
	}
	return s.busy(t.ID)
}

func (s *Service) overRate(ctx context.Context, t Task) bool {
	now := s.now()
	over := func(id string, most int64, in time.Duration) bool {
		n, err := s.q.CountStartedTaskEvents(ctx, db.CountStartedTaskEventsParams{TaskID: id, Since: now.Add(-in).Unix()})
		return err != nil || n >= most
	}
	if over("", MaxHourAll, time.Hour) {
		return true
	}
	if t.Agent != "" {
		return over(t.ID, 1, MinAgentGap) || over(t.ID, MaxDayPrompt, day)
	}
	if t.Kind == KindAgent {
		return over(t.ID, MaxHourPrompt, time.Hour) || over(t.ID, MaxDayPrompt, day)
	}
	return over(t.ID, MaxHourScript, time.Hour) || over(t.ID, MaxDayScript, day)
}

// Pump starts the events whose tasks are free: one at a time for each task, in the order they came. It answers how many started.
func (s *Service) Pump(ctx context.Context) int {
	if s.holding() {
		return 0
	}
	s.pumpMu.Lock()
	defer s.pumpMu.Unlock()
	now := s.now()
	_ = s.q.PruneTaskEvents(ctx, now.Add(-eventKeep).Unix())
	rows, err := s.q.QueuedTaskEvents(ctx)
	if err != nil {
		return 0
	}
	seen, n := map[string]bool{}, 0
	for _, r := range rows {
		if seen[r.TaskID] {
			continue
		}
		if now.Sub(time.Unix(r.At, 0)) > eventExpiry {
			_ = s.q.DropTaskEvent(ctx, db.DropTaskEventParams{TaskID: r.TaskID, EventID: r.EventID})
			continue
		}
		seen[r.TaskID] = true
		t, err := s.Get(ctx, r.TaskID)
		if err != nil || !t.Enabled || t.Hook == nil {
			_ = s.q.DropTaskEvents(ctx, r.TaskID)
			continue
		}
		if s.working(t) || s.edited(t) || s.overRate(ctx, t) {
			continue
		}
		var e hooks.Event
		ok := json.Unmarshal([]byte(r.Payload), &e) == nil
		if ok && s.readable != nil && !s.readable(ctx, e.Kind, e.ID, e.App) {
			_ = s.q.DropTaskEvent(ctx, db.DropTaskEventParams{TaskID: r.TaskID, EventID: r.EventID})
			s.note(ctx, t, StatusNoAccess)
			continue
		}
		// The event is marked before the run starts: a crash between the two loses a run and never repeats one.
		if started, err := s.q.StartTaskEvent(ctx, db.StartTaskEventParams{StartedAt: now.Unix(), TaskID: r.TaskID, EventID: r.EventID}); err != nil || started == 0 || !ok {
			continue
		}
		t.Fired = &e
		err = s.trigger(ctx, t)
		if errors.Is(err, runs.ErrQueueFull) || errors.Is(err, ErrBusy) {
			_ = s.q.RequeueTaskEvent(ctx, db.RequeueTaskEventParams{Payload: r.Payload, TaskID: r.TaskID, EventID: r.EventID})
			continue
		}
		if err == nil {
			n++
			s.tell(t, e.Kind, NoticeStarted)
		}
	}
	if len(seen) > 0 && len(rows) > len(seen) && n > 0 {
		s.kick()
	}
	return n
}

func (s *Service) unhook(ctx context.Context, t Task) error {
	_ = s.q.DropTaskEvents(ctx, t.ID)
	if s.q.SetTaskHook(ctx, db.SetTaskHookParams{Name: t.Name, UpdatedAt: s.now().Unix(), ID: t.ID}) != nil {
		return ErrStorage
	}
	return nil
}

// SyncHooks makes the tasks of the hooks skills declare the same as what is in force. A hook the owner turned off stays off.
func (s *Service) SyncHooks(ctx context.Context, all map[string]declare.Declared) error {
	rows, err := s.q.TasksOfSource(ctx, SourceSkill)
	if err != nil {
		return ErrStorage
	}
	have := map[string]Task{}
	for _, r := range rows {
		have[r.Source+" "+r.SourceKey] = fromRow(r)
	}
	var failed error
	for _, slug := range slices.Sorted(maps.Keys(all)) {
		for _, h := range all[slug].Hooks {
			at := SourceSkill + slug + " " + h.Key()
			if h.Waits() {
				// The task stays without its trigger, so the owner's choice to turn it off outlives an empty setting.
				if old, ok := have[at]; ok {
					delete(have, at)
					if old.Hook != nil {
						if err := s.unhook(ctx, old); err != nil {
							failed = err
						}
					}
				}
				continue
			}
			f, err := h.Valid()
			if err != nil {
				continue
			}
			name := h.Title
			if name == "" {
				name = slug + " " + h.Run
			}
			in, err := s.Validate(Input{Name: name, Kind: KindScript, Enabled: true, Ref: slug + "#" + h.Run, Hook: &f, LeaveOpen: h.LeaveOpen})
			if err != nil {
				continue
			}
			old, ok := have[at]
			delete(have, at)
			switch {
			case !ok:
				if n, err := s.q.CountTasks(ctx); err != nil || n >= MaxTasks {
					failed = ErrTooMany
					continue
				}
				if _, err := s.insert(ctx, saver{}, in, SourceSkill+slug, h.Key()); err != nil {
					failed = err
				}
			case old.Name != in.Name || hookText(old.Hook) != hookText(in.Hook):
				_ = s.q.DropTaskEvents(ctx, old.ID)
				if err := s.q.SetTaskHook(ctx, db.SetTaskHookParams{Name: in.Name, Hook: hookText(in.Hook), UpdatedAt: s.now().Unix(), ID: old.ID}); err != nil {
					failed = ErrStorage
				}
			}
		}
	}
	for _, t := range have {
		if err := s.remove(ctx, t.ID); err != nil && !errors.Is(err, ErrNotFound) {
			failed = err
		}
	}
	return failed
}
