package helper

import (
	"context"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const mostHeld = 128

// held is what lies here for the main machine, nil while that is not known. Its phones are not named yet.
func (h *Helper) held(ctx context.Context) *wire.Held {
	if h.o.Apps == nil || !h.o.Apps.Here() {
		return nil
	}
	list, err := h.o.Apps.State(ctx)
	if err != nil || len(list) > mostHeld {
		return nil
	}
	out := &wire.Held{Phones: []wire.HeldPhone{}, Apps: make([]wire.HeldApp, 0, len(list))}
	for _, a := range list {
		out.Apps = append(out.Apps, wire.HeldApp{App: a.App, Placement: a.Placement, Plan: a.Plan, State: a.State, Trial: a.Trial})
	}
	return out
}
