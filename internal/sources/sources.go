// Package sources runs the sources of widget modules on their schedule and keeps what they answer for the views
// (DECISIONS 210). A source is a function of a module with a source spec; each run is a normal run through internal/runs.
package sources

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MaxPerTick is how many sources start in one pass, the earliest first; the rest wait for the next pass.
	MaxPerTick = 8
	// Busy is the wait before a source that found the queue full is tried again.
	Busy     = time.Minute
	maxError = 400
)

type Skills interface {
	List(ctx context.Context) ([]skills.Skill, error)
}

type Runs interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Active() (running, queued []runs.SkillRun)
}

type Deps struct {
	Q      *db.Queries
	Skills Skills
	Runs   Runs
	Now    func() time.Time
	Log    *slog.Logger
	// Seed is the server's seed of spread-out times (tasks.Service.Seed).
	Seed func() string
	// Zone is the time zone the schedule runs in.
	Zone func() *time.Location
	// Window is the service window for sources with window service.
	Window schedule.Window
	// Held says that scheduled work waits now, as during a service pass.
	Held func() bool
	// Retry is the wait before try attempt+1 after a passing failure (repair.RetryDelay).
	Retry func(seed, key string, attempt int) time.Duration
	// Changed is called when what a module's views read changed (views.Service.Touch).
	Changed func(slug string)
	// Hide masks the values of the Stash in the reason a source failed for.
	Hide func([]byte) []byte
}

type Service struct {
	d    Deps
	mu   sync.Mutex
	stop context.CancelFunc
	wg   sync.WaitGroup
}

func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Seed == nil {
		d.Seed = func() string { return "" }
	}
	if d.Zone == nil {
		d.Zone = func() *time.Location { return time.UTC }
	}
	if d.Changed == nil {
		d.Changed = func(string) {}
	}
	return &Service{d: d}
}

// Ref is how a run names a source.
func Ref(slug, name string) string { return slug + "#" + name }

type due struct {
	slug, name string
	spec       scripthost.SourceSpec
	at         int64
}

// Next is the regular time of a source after t: its every with the phase of its ref.
func (s *Service) Next(spec scripthost.SourceSpec, ref string, t time.Time) time.Time {
	e, err := schedule.ParseEvery(skills.EverySpec(spec))
	if err != nil {
		return t.Add(time.Duration(max(spec.Minutes, 10)) * time.Minute)
	}
	return e.Next(t.In(s.d.Zone()), s.d.Seed(), ref, s.d.Window)
}

// Tick starts the sources that are due: approved sources of active modules never run, whose code changed since
// their last try, or whose time came. It answers how many started.
func (s *Service) Tick(ctx context.Context) int {
	if s.d.Held != nil && s.d.Held() {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.d.Skills.List(ctx)
	if err != nil {
		return 0
	}
	rows, err := s.d.Q.ListAllModuleSources(ctx)
	if err != nil {
		return 0
	}
	kept := map[string]db.ModuleSource{}
	for _, r := range rows {
		kept[Ref(r.Skill, r.Source)] = r
	}
	now := s.d.Now()
	var list []due
	live := map[string]bool{}
	for _, sk := range all {
		for _, f := range sk.Functions {
			if f.Source == nil {
				continue
			}
			ref := Ref(sk.Slug, f.Name)
			live[ref] = true
			if sk.State != skills.StateActive || f.Status != skills.StatusApproved {
				continue
			}
			r, had := kept[ref]
			at := r.NextAt
			if !had || at == 0 || r.TriedAt < sk.UpdatedAt {
				at = now.Unix()
			}
			if at <= now.Unix() {
				list = append(list, due{slug: sk.Slug, name: f.Name, spec: *f.Source, at: at})
			}
		}
	}
	for _, r := range rows {
		if !live[Ref(r.Skill, r.Source)] {
			_ = s.d.Q.DeleteModuleSource(ctx, db.DeleteModuleSourceParams{Skill: r.Skill, Source: r.Source})
		}
	}
	slices.SortFunc(list, func(a, b due) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(Ref(a.slug, a.name), Ref(b.slug, b.name)))
	})
	busy := map[string]bool{}
	running, queued := s.d.Runs.Active()
	for _, r := range slices.Concat(running, queued) {
		busy[r.Ref] = true
	}
	n := 0
	for _, d := range list {
		if n == MaxPerTick {
			break
		}
		ref := Ref(d.slug, d.name)
		if busy[ref] {
			continue
		}
		next := s.Next(d.spec, ref, now).Unix()
		if err := s.d.Q.PlanModuleSource(ctx, db.PlanModuleSourceParams{Skill: d.slug, Source: d.name, TriedAt: now.Unix(), NextAt: next}); err != nil {
			continue
		}
		_, err := s.d.Runs.Submit(context.WithoutCancel(ctx), runs.Request{
			Ref: ref, Params: json.RawMessage("{}"), CallerLabel: "Source " + d.name,
			Caller: skills.Caller{Kind: skills.CallerSource, ID: ref, Unattended: true},
		})
		if err != nil {
			s.d.Log.Warn("sources: could not start", "ref", ref, "err", err)
			_ = s.d.Q.SetModuleSourceNext(ctx, db.SetModuleSourceNextParams{Skill: d.slug, Source: d.name, NextAt: min(next, now.Add(Busy).Unix())})
			continue
		}
		n++
	}
	return n
}

// Keep stores what a run of a source answered, or why it failed. A passing failure is tried again sooner, never later
// than its regular time; what the source answered before stays and is shown as stale.
func (s *Service) Keep(ctx context.Context, r skills.SourceResult) {
	now := s.d.Now()
	ref := Ref(r.Slug, r.Name)
	next := s.Next(r.Spec, ref, now).Unix()
	if old, err := s.d.Q.GetModuleSource(ctx, db.GetModuleSourceParams{Skill: r.Slug, Source: r.Name}); err == nil && old.NextAt > now.Unix() {
		next = old.NextAt
	}
	if r.Err == nil {
		if err := s.d.Q.PutModuleSourceData(ctx, db.PutModuleSourceDataParams{Skill: r.Slug, Source: r.Name, Data: string(r.Data), UpdatedAt: now.Unix(), Tree: r.Tree, NextAt: next}); err != nil {
			s.d.Log.Warn("sources: could not keep", "ref", ref, "err", err)
			return
		}
		s.d.Changed(r.Slug)
		return
	}
	attempts := int64(1)
	if old, err := s.d.Q.GetModuleSource(ctx, db.GetModuleSourceParams{Skill: r.Slug, Source: r.Name}); err == nil {
		attempts = old.Attempts + 1
	}
	class := cmp.Or(r.Class, skills.ClassBreak)
	if class == skills.ClassTransient && r.Spec.Retry != "none" && s.d.Retry != nil {
		next = min(next, now.Add(s.d.Retry(s.d.Seed(), ref, int(attempts))).Unix())
	}
	why := []byte(r.Err.Error())
	if s.d.Hide != nil {
		why = s.d.Hide(why)
	}
	if err := s.d.Q.PutModuleSourceFailure(ctx, db.PutModuleSourceFailureParams{Skill: r.Slug, Source: r.Name, Error: clip(string(why)), Class: class, Attempts: attempts, NextAt: next}); err != nil {
		s.d.Log.Warn("sources: could not keep the failure", "ref", ref, "err", err)
		return
	}
	s.d.Changed(r.Slug)
}

func clip(s string) string {
	if len(s) <= maxError {
		return s
	}
	s = s[:maxError]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Loaded is what useSource gives a render.
type Loaded struct {
	Data json.RawMessage `json:"data"`
	// UpdatedAt is in milliseconds since the epoch, as a JavaScript Date takes it; 0 while there is no data.
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	Stale     bool   `json:"stale"`
	Error     string `json:"error,omitempty"`
}

// Frame is the data of every source of a module, by name: stale when the last try failed, or when the data is older
// than two periods.
func (s *Service) Frame(ctx context.Context, slug string, specs map[string]scripthost.SourceSpec) map[string]any {
	rows, err := s.d.Q.ListModuleSources(ctx, slug)
	if err != nil {
		return nil
	}
	now := s.d.Now()
	out := map[string]any{}
	for _, r := range rows {
		spec, ok := specs[r.Source]
		if !ok {
			continue
		}
		l := Loaded{Data: json.RawMessage("null"), Error: r.Error}
		if r.UpdatedAt > 0 && r.Data != "" {
			l.Data, l.UpdatedAt = json.RawMessage(r.Data), r.UpdatedAt*1000
			old := now.Sub(time.Unix(r.UpdatedAt, 0)) > 2*time.Duration(spec.Minutes)*time.Minute
			l.Stale = r.Error != "" || old
		}
		out[r.Source] = l
	}
	return out
}

// Version names what the views of a module read of its sources, so that they are drawn again when it changes.
func (s *Service) Version(ctx context.Context, slug string) (string, error) {
	rows, err := s.d.Q.ListModuleSources(ctx, slug)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	h := sha256.New()
	for _, r := range rows {
		_, _ = fmt.Fprintf(h, "%s=%s/%s/%s\n", r.Source, strconv.FormatInt(r.UpdatedAt, 10), r.Error, strconv.FormatInt(r.Attempts, 10))
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
}

// Status is the state of one source, for the panel and the agent.
type Status struct {
	Source    string `json:"source"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	Error     string `json:"error,omitempty"`
	Class     string `json:"class,omitempty" enum:",transient,local,break"`
	Attempts  int64  `json:"attempts"`
	NextAt    int64  `json:"nextAt,omitempty"`
}

// List is the state of the sources of a module.
func (s *Service) List(ctx context.Context, slug string) ([]Status, error) {
	rows, err := s.d.Q.ListModuleSources(ctx, slug)
	if err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(rows))
	for _, r := range rows {
		out = append(out, Status{Source: r.Source, UpdatedAt: r.UpdatedAt, Error: r.Error, Class: r.Class, Attempts: r.Attempts, NextAt: r.NextAt})
	}
	return out, nil
}

// Forget drops what the sources of a deleted module kept.
func (s *Service) Forget(ctx context.Context, slug string) error {
	return s.d.Q.DeleteModuleSources(ctx, slug)
}

// Start ticks every so often until Close.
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
