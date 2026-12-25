// Package sources runs the sources of widget modules on their schedule and keeps what they answer for the views
// (DECISIONS 210). A source is a function of a module with a source spec; each run is a normal run through internal/runs.
package sources

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MaxPerTick is how many sources start in one pass, the earliest first; the rest wait for the next pass.
	MaxPerTick = 8
	// InFlight is how many runs of sources wait or run at once when Deps.Limit is not set; with it, that many.
	InFlight = 2
	// Busy is the wait before a source that found the queue full is tried again.
	Busy     = time.Minute
	maxError = 400
	// Probe is how often one source that needs the network still runs while the server is offline.
	Probe = 2 * time.Minute
)

type Skills interface {
	List(ctx context.Context) ([]skills.Skill, error)
	Get(ctx context.Context, slug string) (skills.Skill, error)
	// SourceConfig names the settings the sources of a module get (skills.Service.SourceConfig).
	SourceConfig(ctx context.Context, sk skills.Skill) string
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
	// Hide masks the values of the Stash in what a source answered and in the reason it failed for.
	Hide func([]byte) []byte
	// Limit is how many jobs the host runs at once (capacity.Service.Limit): sources never take more of the run queue.
	Limit func() int
	// Offline says that the server lost its network (repair.Offline): sources that need it wait, but for one probe at a time.
	Offline func() bool
	// Repairing says that an agent repairs the source ref now (repair.Service.Repairing).
	Repairing func(ctx context.Context, ref string) bool
	// Off are the modules whose service the owner switched off: their sources wait until it is on again.
	Off func(ctx context.Context) (map[string]bool, error)
}

type Service struct {
	d    Deps
	mu   sync.Mutex
	stop context.CancelFunc
	wg   sync.WaitGroup

	state sync.Mutex
	// kept are the runs whose end Keep already stored; Finished stores the others.
	kept map[string]bool
	// specs are the specs of the sources by ref, as the last pass or drawing saw them.
	specs map[string]scripthost.SourceSpec
	last  time.Time

	back   atomic.Bool
	probed time.Time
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
	if d.Offline == nil {
		d.Offline = func() bool { return false }
	}
	if d.Repairing == nil {
		d.Repairing = func(context.Context, string) bool { return false }
	}
	if d.Off == nil {
		d.Off = func(context.Context) (map[string]bool, error) { return nil, nil }
	}
	return &Service{d: d, kept: map[string]bool{}, specs: map[string]scripthost.SourceSpec{}}
}

// Ref is how a run names a source.
func Ref(slug, name string) string { return slug + "#" + name }

type due struct {
	slug, name, ranWith string
	spec                scripthost.SourceSpec
	at                  int64
	net                 bool
}

// Next is the regular time of a source after t: its every with the phase of its ref.
func (s *Service) Next(spec scripthost.SourceSpec, ref string, t time.Time) time.Time {
	e, err := schedule.ParseEvery(skills.EverySpec(spec))
	if err != nil {
		return t.Add(time.Duration(max(spec.Minutes, 10)) * time.Minute)
	}
	return e.Next(t.In(s.d.Zone()), s.d.Seed(), ref, s.d.Window)
}

// Back makes the next pass try every source that failed for a passing reason once: the server is online again.
func (s *Service) Back() { s.back.Store(true) }

// Recheck makes the next pass try the other broken sources of the module whose ref was just repaired: they may have
// failed meanwhile, when one repair of a module at a time left no place for them.
func (s *Service) Recheck(ctx context.Context, ref string) {
	slug, _, err := skills.ParseRef(ref)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.d.Q.ListModuleSources(ctx, slug)
	if err != nil {
		return
	}
	now := s.d.Now().Unix()
	s.state.Lock()
	specs := s.specs
	s.state.Unlock()
	for _, r := range rows {
		own := Ref(r.Skill, r.Source)
		if own != ref && r.Error != "" && r.Class == skills.ClassBreak && r.NextAt > now && specs[own].Retry != "none" {
			_ = s.d.Q.SetModuleSourceNext(ctx, db.SetModuleSourceNextParams{Skill: r.Skill, Source: r.Source, NextAt: now})
		}
	}
}

func needsNet(f skills.Function) bool { return slices.Contains(f.Needs, "net") }

// Tick starts the sources that are due: approved sources of active modules nobody edits now that never ran, whose
// code or settings changed since their last try, or whose time came. The earliest go first, and never more than
// the host's limit of jobs of them wait or run at once. It answers how many started.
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
	off, err := s.d.Off(ctx)
	if err != nil {
		return 0
	}
	kept := map[string]db.ModuleSource{}
	for _, r := range rows {
		kept[Ref(r.Skill, r.Source)] = r
	}
	now := s.d.Now()
	back, offline := s.back.Swap(false), s.d.Offline()
	var list []due
	live := map[string]bool{}
	specs := map[string]scripthost.SourceSpec{}
	ranWith := map[string]string{}
	turned := map[string]bool{}
	s.state.Lock()
	last := s.last
	s.state.Unlock()
	for _, sk := range all {
		for _, f := range sk.Functions {
			if f.Source == nil {
				continue
			}
			ref := Ref(sk.Slug, f.Name)
			live[ref], specs[ref] = true, *f.Source
			r, had := kept[ref]
			if had && r.UpdatedAt > 0 {
				if at := staleAt(r, *f.Source); at > last.Unix() && at <= now.Unix() {
					turned[sk.Slug] = true
				}
			}
			if !ready(sk, f) || off[sk.Slug] {
				continue
			}
			with, ok := ranWith[sk.Slug]
			if !ok {
				with = s.ranWith(ctx, sk)
				ranWith[sk.Slug] = with
			}
			if back && r.Class == skills.ClassTransient && f.Source.Retry != "none" && r.NextAt > now.Unix() {
				r.NextAt = now.Unix()
				_ = s.d.Q.SetModuleSourceNext(ctx, db.SetModuleSourceNextParams{Skill: sk.Slug, Source: f.Name, NextAt: r.NextAt})
			}
			at := r.NextAt
			if !had || at == 0 || r.RanWith != with {
				at = now.Unix()
			}
			if at <= now.Unix() {
				list = append(list, due{slug: sk.Slug, name: f.Name, spec: *f.Source, at: at, ranWith: with, net: needsNet(f)})
			}
		}
	}
	s.state.Lock()
	s.specs, s.last = specs, now
	s.state.Unlock()
	for _, slug := range slices.Sorted(maps.Keys(turned)) {
		s.d.Changed(slug)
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
	room := InFlight
	if s.d.Limit != nil {
		room = max(1, s.d.Limit())
	}
	for _, r := range slices.Concat(running, queued) {
		busy[r.Ref] = true
		if r.CallerKind == skills.CallerSource {
			room--
		}
	}
	n := 0
	for _, d := range list {
		if n == MaxPerTick || n >= room {
			break
		}
		ref := Ref(d.slug, d.name)
		if busy[ref] {
			continue
		}
		if offline && d.net {
			if now.Sub(s.probed) < Probe {
				continue
			}
		}
		if _, err := s.start(ctx, d, now); err != nil {
			s.d.Log.Warn("sources: could not start", "ref", ref, "err", err)
			continue
		}
		if offline && d.net {
			s.probed = now
		}
		n++
	}
	return n
}

func (s *Service) start(ctx context.Context, d due, now time.Time) (runs.SkillRun, error) {
	ref := Ref(d.slug, d.name)
	next := s.Next(d.spec, ref, now).Unix()
	if err := s.d.Q.PlanModuleSource(ctx, db.PlanModuleSourceParams{Skill: d.slug, Source: d.name, TriedAt: now.Unix(), NextAt: next, RanWith: d.ranWith}); err != nil {
		return runs.SkillRun{}, err
	}
	r, err := s.d.Runs.Submit(context.WithoutCancel(ctx), runs.Request{
		Ref: ref, Params: json.RawMessage("{}"), CallerLabel: "Source " + d.name,
		Caller: skills.Caller{Kind: skills.CallerSource, ID: ref, Unattended: true},
	})
	if err != nil {
		_ = s.d.Q.SetModuleSourceNext(ctx, db.SetModuleSourceNextParams{Skill: d.slug, Source: d.name, NextAt: min(next, now.Add(Busy).Unix())})
	}
	return r, err
}

// Keep stores what a run of a source answered, or why it failed. A passing failure is tried again sooner, never later
// than its regular time; what the source answered before stays and is shown as stale.
func (s *Service) Keep(ctx context.Context, r skills.SourceResult) {
	s.keep(ctx, r, reasonOf(r.Err, cmp.Or(r.Class, skills.ClassBreak)))
}

func (s *Service) keep(ctx context.Context, r skills.SourceResult, reason string) {
	if r.Run != "" {
		s.state.Lock()
		s.kept[r.Run] = true
		s.state.Unlock()
	}
	now := s.d.Now()
	ref := Ref(r.Slug, r.Name)
	next := s.Next(r.Spec, ref, now).Unix()
	if old, err := s.d.Q.GetModuleSource(ctx, db.GetModuleSourceParams{Skill: r.Slug, Source: r.Name}); err == nil && old.NextAt > now.Unix() {
		next = old.NextAt
	}
	if r.Err == nil {
		data := r.Data
		if s.d.Hide != nil {
			data = s.d.Hide(data)
		}
		if err := s.d.Q.PutModuleSourceData(ctx, db.PutModuleSourceDataParams{Skill: r.Slug, Source: r.Name, Data: string(data), UpdatedAt: now.Unix(), Tree: r.Tree, NextAt: next}); err != nil {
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
	why := []byte(errtext.Of(r.Err))
	if s.d.Hide != nil {
		why = s.d.Hide(why)
	}
	if err := s.d.Q.PutModuleSourceFailure(ctx, db.PutModuleSourceFailureParams{Skill: r.Slug, Source: r.Name, Error: clip(string(why)), Reason: reason, Class: class, Attempts: attempts, NextAt: next}); err != nil {
		s.d.Log.Warn("sources: could not keep the failure", "ref", ref, "err", err)
		return
	}
	s.d.Changed(r.Slug)
}

// Finished keeps why a run of a source ended before it could answer: it was refused, the module was paused, or it
// waited too long for its place. Keep stored every other end already.
func (s *Service) Finished(r runs.SkillRun) {
	s.state.Lock()
	done := s.kept[r.ID]
	delete(s.kept, r.ID)
	spec, known := s.specs[r.Ref]
	s.state.Unlock()
	if done || r.CallerKind != skills.CallerSource || r.Status != runs.StatusFailed && r.Status != runs.StatusTimedOut {
		return
	}
	slug, name, err := skills.ParseRef(r.Ref)
	if err != nil {
		return
	}
	class, reason := skills.ClassLocal, ReasonNotStarted
	if r.Failure != nil && r.Failure.Class != "" {
		class = r.Failure.Class
		reason = reasonOf(nil, class)
	}
	if !known {
		spec = scripthost.SourceSpec{Retry: "none"}
	}
	s.keep(context.Background(), skills.SourceResult{Slug: slug, Name: name, Spec: spec, Err: errors.New(cmp.Or(r.Error, r.Status)), Class: class}, reason)
}

// staleAt is when what a source answered gets older than two of its periods.
func staleAt(r db.ModuleSource, spec scripthost.SourceSpec) int64 {
	return r.UpdatedAt + 2*int64(spec.Minutes)*60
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

// Frame is the data of every source of a module, by name: stale when the last try failed, when the data is older
// than two periods, or when other code than tree answered it.
func (s *Service) Frame(ctx context.Context, slug, tree string, specs map[string]scripthost.SourceSpec) map[string]any {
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
			l.Stale = r.Error != "" || staleAt(r, spec) <= now.Unix() || tree != "" && r.Tree != tree
		}
		out[r.Source] = l
	}
	return out
}

// Version names what the views of a module read of its sources, so that they are drawn again when it changes,
// also when what a source answered got stale by its age; Tick tells the views when that happens.
func (s *Service) Version(ctx context.Context, slug string) (string, error) {
	rows, err := s.d.Q.ListModuleSources(ctx, slug)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	now := s.d.Now().Unix()
	s.state.Lock()
	specs := s.specs
	s.state.Unlock()
	h := sha256.New()
	for _, r := range rows {
		spec, known := specs[Ref(r.Skill, r.Source)]
		old := known && r.UpdatedAt > 0 && staleAt(r, spec) <= now
		_, _ = fmt.Fprintf(h, "%s=%s/%s/%s/%t\n", r.Source, strconv.FormatInt(r.UpdatedAt, 10), r.Error, strconv.FormatInt(r.Attempts, 10), old)
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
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
