package stats

import (
	"context"
	"database/sql"
	"maps"
	"time"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/stats/statsdb"
)

// Counter is what the places of events call. No call fails, waits or takes a text that could be sent: what is not on the
// closed list of contracts/ingest is dropped, and the name of a model leaves only if popcan.app publishes it.
type Counter interface {
	Mark(f Flag)
	Add(c Count, n int64)
	Highest(g Gauge, n int64)
	// Tokens are those in and out without the ones read from a cache. agent is the provider as usage names it.
	Tokens(agent, model string, n int64)
	PhoneFault(code string)
	AgentFault(code string)
	Opened(section string, wide bool)
}

var _ Counter = (*Service)(nil)

const (
	kindCounter = "counter"
	kindGauge   = "gauge"
	kindModel   = "model"

	// maxNames is how many names of models wait in memory; the next ones are counted as ingest.Other.
	maxNames = 64
	maxName  = 128

	endless = "9999-12-31"
)

type cell struct{ day, kind, name string }

type pending struct {
	cells  map[cell]int64
	once   map[string]string
	models map[string]bool
}

func newPending() pending {
	return pending{cells: map[cell]int64{}, once: map[string]string{}, models: map[string]bool{}}
}

func (s *Service) Mark(f Flag) {
	if name, ok := f.key(); ok {
		s.count(name, 1)
	}
}

func (s *Service) Add(c Count, n int64) {
	if name, ok := c.key(); ok {
		s.count(name, n)
	}
}

func (s *Service) Highest(g Gauge, n int64) {
	name, ok := g.key()
	if s == nil || !ok || n < 0 || !s.counting.Load() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.counting.Load() {
		return
	}
	at := cell{s.today(), kindGauge, name}
	s.wait.cells[at] = max(s.wait.cells[at], n)
}

func (s *Service) Tokens(agent, model string, n int64) {
	if s == nil || n <= 0 || !s.counting.Load() {
		return
	}
	n = min(n, ingest.MaxTokens)
	key, ok := ingest.KeyAgentTokens(agent)
	if !ok {
		key, _ = ingest.KeyAgentTokens(ingest.Other)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.counting.Load() {
		return
	}
	if !s.wait.models[model] {
		if model == "" || len(model) > maxName || len(s.wait.models) >= maxNames {
			model = ingest.Other
		}
		s.wait.models[model] = true
	}
	s.wait.cells[cell{s.today(), kindCounter, key}] += n
	s.wait.cells[cell{s.today(), kindModel, model}] += n
}

func (s *Service) PhoneFault(code string) {
	if key, ok := ingest.KeyPhoneFault(code); ok {
		s.count(key, 1)
	}
}

func (s *Service) AgentFault(code string) {
	if key, ok := ingest.KeyAgentFault(code); ok {
		s.count(key, 1)
	}
}

func (s *Service) Opened(section string, wide bool) {
	key, ok := ingest.KeySection(section)
	if !ok {
		return
	}
	s.count(key, 1)
	if wide {
		s.count(ingest.KeyPanelWide, 1)
	} else {
		s.count(ingest.KeyPanelSmall, 1)
	}
	if section == achievements {
		s.SendSoon()
	}
}

// today is the only time a number has: the day in UTC.
func (s *Service) today() string { return dayOf(s.o.Now()) }

func dayOf(t time.Time) string { return t.UTC().Format(time.DateOnly) }

func (s *Service) count(name string, n int64) {
	if s == nil || n <= 0 || !s.counting.Load() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.counting.Load() {
		return
	}
	day := s.today()
	if s.keys[name].Once {
		if s.once[name] {
			return
		}
		s.once[name] = true
		s.wait.once[name] = day
	}
	s.wait.cells[cell{day, kindCounter, name}] += n
}

// Flush writes what was counted since the last time. What cannot be written stays in memory for the next one.
func (s *Service) Flush(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.work.Lock()
	defer s.work.Unlock()
	return s.flush(ctx)
}

func (s *Service) flush(ctx context.Context) error {
	if today := s.today(); s.pruned != today && !s.o.Now().Before(sane) {
		first := dayOf(s.o.Now().AddDate(0, 0, -ingest.MaxPastDays))
		if err := s.q.ForgetDays(ctx, statsdb.ForgetDaysParams{First: first, Last: endless}); err != nil {
			return err
		}
		s.pruned = today
	}
	s.mu.Lock()
	got := s.wait
	s.wait = newPending()
	s.mu.Unlock()
	if len(got.cells) == 0 && len(got.once) == 0 {
		return nil
	}
	names := map[string]string{}
	for name := range got.models {
		names[name] = s.published(ctx, name)
	}
	err := s.tx(ctx, func(q *statsdb.Queries) error {
		for at, n := range got.cells {
			var err error
			switch at.kind {
			case kindGauge:
				err = q.Raise(ctx, statsdb.RaiseParams{Day: at.day, Name: at.name, Total: n})
			case kindModel:
				err = q.CountOn(ctx, statsdb.CountOnParams{Day: at.day, Kind: at.kind, Name: names[at.name], Total: n})
			default:
				err = q.CountOn(ctx, statsdb.CountOnParams{Day: at.day, Kind: at.kind, Name: at.name, Total: n})
			}
			if err != nil {
				return err
			}
		}
		for name, day := range got.once {
			if err := q.PutOnce(ctx, statsdb.PutOnceParams{Name: name, Day: day}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.giveBack(got)
	}
	return err
}

func (s *Service) giveBack(p pending) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for at, n := range p.cells {
		if at.kind == kindGauge {
			s.wait.cells[at] = max(s.wait.cells[at], n)
			continue
		}
		s.wait.cells[at] += n
	}
	maps.Copy(s.wait.once, p.once)
	for name := range p.models {
		s.wait.models[name] = true
	}
}

// published is the name under which popcan.app lists a model, and ingest.Other for every other one.
func (s *Service) published(ctx context.Context, name string) string {
	if s.o.Model == nil {
		return ingest.Other
	}
	id, ok := s.o.Model(ctx, name)
	if !ok || !ingest.ValidModel(id) {
		return ingest.Other
	}
	return id
}

// dropWaiting forgets what is in memory. The caller holds work.
func (s *Service) dropWaiting() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name := range s.wait.once {
		delete(s.once, name)
	}
	s.wait = newPending()
}

func (s *Service) tx(ctx context.Context, f func(*statsdb.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
