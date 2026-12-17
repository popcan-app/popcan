package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxSnapshot   = 64 << 10
	MaxSnapshots  = 100
	maxSnapshots  = 20
	maxHandoff    = 1000
	FailedHandoff = "handoff"
)

// Snapshot is what one run kept for the next ones.
type Snapshot struct {
	At   int64           `json:"at"`
	Run  string          `json:"run,omitempty"`
	Data json.RawMessage `json:"data"`
}

// Snapshots keeps what runs save to compare with. An owner is a task, or a function when no task runs it.
type Snapshots struct {
	Q    *db.Queries
	Now  func() time.Time
	Hide func([]byte) []byte
}

// SkillSnapshots is the owner of the snapshots of a function that no task started.
func SkillSnapshots(slug, fn string) string { return "skill:" + slug + "#" + fn }

func (s Snapshots) Save(ctx context.Context, owner, run string, data json.RawMessage) error {
	if !json.Valid(data) || len(data) > MaxSnapshot {
		return fmt.Errorf("%w: a snapshot is JSON of at most %d bytes", scripthost.ErrScript, MaxSnapshot)
	}
	if s.Hide != nil {
		if data = s.Hide(data); !json.Valid(data) {
			return ErrStorage
		}
	}
	if err := s.Q.AddTaskSnapshot(ctx, db.AddTaskSnapshotParams{Owner: owner, RunID: run, Data: string(data), At: s.Now().Unix()}); err != nil {
		return ErrStorage
	}
	_ = s.Q.PruneTaskSnapshots(ctx, db.PruneTaskSnapshotsParams{Owner: owner, Keep: MaxSnapshots})
	return nil
}

// Last answers the newest snapshots, the newest first.
func (s Snapshots) Last(ctx context.Context, owner string, n int) ([]Snapshot, error) {
	if n < 1 || n > maxSnapshots {
		return nil, fmt.Errorf("%w: ask for 1 to %d snapshots", scripthost.ErrScript, maxSnapshots)
	}
	rows, err := s.Q.LastTaskSnapshots(ctx, db.LastTaskSnapshotsParams{Owner: owner, Limit: int64(n)})
	if err != nil {
		return nil, ErrStorage
	}
	out := []Snapshot{}
	for _, r := range rows {
		out = append(out, Snapshot{At: r.At * 1000, Run: r.RunID, Data: json.RawMessage(r.Data)})
	}
	return out, nil
}

func (s *Service) Snapshots() Snapshots {
	return Snapshots{Q: s.q, Now: s.now, Hide: s.deps.Hide}
}

type (
	saveSnapshot  func(ctx context.Context, data json.RawMessage) error
	lastSnapshots func(ctx context.Context, n int) ([]Snapshot, error)
)

func taskModule(save saveSnapshot, last lastSnapshots) scripthost.Module {
	return scripthost.Module{
		"saveSnapshot": {Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
			if len(a) == 0 {
				return nil, errArgs
			}
			b, err := json.Marshal(a[0])
			if err != nil {
				return nil, errArgs
			}
			return nil, save(ctx, b)
		}},
		"lastSnapshots": {Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
			n := 1
			if len(a) > 0 && a[0] != nil {
				var err error
				if n, err = num(a, 0); err != nil {
					return nil, err
				}
			}
			return last(ctx, n)
		}},
	}
}

func (s *Service) snapshotModule(slug, fn string, h Hooks) scripthost.Module {
	owner := h.TaskID
	if owner == "" {
		owner = SkillSnapshots(slug, fn)
	}
	st := s.Snapshots()
	return taskModule(func(ctx context.Context, data json.RawMessage) error {
		if h.DryRun {
			if len(data) > MaxSnapshot {
				return fmt.Errorf("%w: a snapshot is JSON of at most %d bytes", scripthost.ErrScript, MaxSnapshot)
			}
			return nil
		}
		return st.Save(ctx, owner, h.RunID, data)
	}, func(ctx context.Context, n int) ([]Snapshot, error) { return st.Last(ctx, owner, n) })
}

// testTaskModule keeps the snapshots of one test file; it starts with those in fixtures/snapshots.json, the newest first.
func testTaskModule(files scripthost.Files) scripthost.Module {
	var mu sync.Mutex
	all := []Snapshot{}
	if raw, ok := files["fixtures/snapshots.json"]; ok {
		_ = json.Unmarshal([]byte(raw), &all)
	}
	return taskModule(func(_ context.Context, data json.RawMessage) error {
		if len(data) > MaxSnapshot {
			return errArgs
		}
		mu.Lock()
		defer mu.Unlock()
		all = append([]Snapshot{{At: fixedTestClock().UnixMilli(), Run: "test", Data: data}}, all...)
		return nil
	}, func(_ context.Context, n int) ([]Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		if n < 1 || n > maxSnapshots {
			return nil, errArgs
		}
		return append([]Snapshot{}, all[:min(n, len(all))]...), nil
	})
}

// agentModule gives up a run to the owner's agent. hand answers the error that ends the run.
func agentModule(hand func(reason string) error) scripthost.Module {
	return scripthost.Module{"handoff": {Call: func(_ context.Context, a []any) (any, error) {
		var in struct {
			Reason string `json:"reason"`
		}
		if len(a) == 0 || a[0] == nil || optObject(a, 0, &in) != nil || strings.TrimSpace(in.Reason) == "" {
			return nil, fmt.Errorf("%w: agent.handoff needs { reason }", scripthost.ErrScript)
		}
		return nil, hand(in.Reason)
	}}}
}

// handoff ends the run as one that failed in a way the agent can look into: the rest is the work of a repair.
func (st *runState) handoff(reason string) error {
	if st.s.deps.Hide != nil {
		reason = string(st.s.deps.Hide([]byte(reason)))
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.dry {
		st.stopped = st.where("agent.handoff")
		return ErrStopped
	}
	st.handed = textcap.Clean(reason, maxHandoff)
	st.waiting = true
	return ErrWaiting
}

func (st *runState) handedOff() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.handed
}

// ErrHandoff ends a run that gave its problem to the agent.
var ErrHandoff = fmt.Errorf("%w: the step handed the problem to the agent", scripthost.ErrScript)

func testAgentModule() scripthost.Module {
	return agentModule(func(reason string) error {
		return fmt.Errorf("%w: agent.handoff: %s", scripthost.ErrScript, textcap.Line(reason, 200))
	})
}
