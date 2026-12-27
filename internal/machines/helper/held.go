package helper

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const mostHeld = 128

// held is what lies here for the main machine, nil while that is not known.
func (h *Helper) held(ctx context.Context) *wire.Held {
	phones, err := h.heldPhones(ctx)
	if err != nil {
		return nil
	}
	apps, err := h.heldApps(ctx)
	if err != nil {
		return nil
	}
	return &wire.Held{Phones: phones, Apps: apps}
}

func (h *Helper) heldPhones(ctx context.Context) ([]wire.HeldPhone, error) {
	list, err := h.o.Phone.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(list) > mostHeld {
		return nil, wire.ErrFull
	}
	h.mu.Lock()
	at := h.placed
	h.mu.Unlock()
	trials, _ := h.o.Phone.(interface{ OnTrial(id string) bool })
	out := make([]wire.HeldPhone, 0, len(list))
	for _, d := range list {
		data, err := h.o.Phone.DataID(ctx, d.ID)
		if err != nil && !errors.Is(err, devices.ErrNotFound) {
			return nil, err
		}
		p := wire.HeldPhone{ID: d.ID, Data: data, State: d.State, Trial: trials != nil && trials.OnTrial(d.ID)}
		if m, ok := devices.As[devices.CopyMarker](h.o.Phone); ok {
			mark, err := m.Mark(ctx, d.ID)
			if err != nil {
				return nil, err
			}
			p.Half = mark.Half
		}
		if d.ID == at.Phone {
			p.Placement = at.Placement
		}
		out = append(out, p)
	}
	return out, nil
}

func (h *Helper) heldApps(ctx context.Context) ([]wire.HeldApp, error) {
	if h.o.Apps == nil {
		return []wire.HeldApp{}, h.o.AppsLost
	}
	if !h.o.Apps.Here() {
		if h.o.Apps.Known() {
			return nil, devices.ErrUnavailable
		}
		return []wire.HeldApp{}, nil
	}
	list, err := h.o.Apps.State(ctx)
	if err != nil {
		return nil, err
	}
	if len(list) > mostHeld {
		return nil, wire.ErrFull
	}
	out := make([]wire.HeldApp, 0, len(list))
	for _, a := range list {
		if a.Before {
			continue
		}
		out = append(out, wire.HeldApp{App: a.App, Placement: a.Placement, Plan: a.Plan, State: a.State, Trial: a.Trial})
	}
	return out, nil
}
