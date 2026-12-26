package serverapps

import (
	"context"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// claim is room on a machine that no other job may count as free.
type claim struct {
	Machine string `json:"machine,omitempty"`
	Bytes   int64  `json:"bytes"`
}

// claim takes the room for a plan, or is errMemory. One job looks at a time, and what it found is written down before the
// next one looks, so that two installations never take the same room.
func (w *work) claim(ctx context.Context, p spec.Plan) error {
	w.m.booking.Lock()
	defer w.m.booking.Unlock()
	if w.d.Missing = w.m.short(ctx, w.app, w.d.Machine, p); w.d.Missing > 0 {
		return errMemory
	}
	if w.kind == Move && !w.d.Wanted {
		return nil
	}
	w.d.Claim = &claim{Machine: w.d.Machine, Bytes: p.Memory()}
	if w.d.Wanted && w.d.Old != "" {
		// Going back needs the room of before.
		if old, err := w.plan(ctx, w.d.Old); err == nil {
			w.d.Claim.Bytes = max(w.d.Claim.Bytes, old.Memory())
		}
	}
	return w.save(ctx)
}

// claims are what the jobs of a machine took for their apps. A job that goes back needs it no more.
func (m *Manager) claims(ctx context.Context, machine string) (map[string]int64, error) {
	jobs, err := m.o.Store.Q.ServerJobsRunning(ctx)
	out := map[string]int64{}
	for _, j := range jobs {
		app, ours := strings.CutPrefix(j.Thing, thingPrefix)
		if d := decodeJob(j.Data); ours && d.Claim != nil && d.Back == "" && d.Claim.Machine == machine {
			out[app] = d.Claim.Bytes
		}
	}
	return out, err
}
