package devicesapi

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
)

type Extras interface {
	CheckCreate(ctx context.Context, names []string, consent map[string]int) error
	Plan(ctx context.Context, device string, names []string, consent map[string]int) error
}

func (h *Handler) checkExtras(ctx context.Context, names []string, consent map[string]int) error {
	if len(names) == 0 {
		return nil
	}
	if h.extras == nil {
		return huma.Error501NotImplemented("extras are not available")
	}
	return h.extras.CheckCreate(ctx, names, consent)
}

func (h *Handler) planExtras(ctx context.Context, device string, names []string, consent map[string]int) {
	if len(names) == 0 {
		return
	}
	if err := h.extras.Plan(ctx, device, names, consent); err != nil {
		h.log.Warn("extras not planned for a new device", "device", device, "err", err)
	}
}
