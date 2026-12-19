package devicesapi

import (
	"context"
	"slices"
)

const (
	DefaultViewerFPS = 30
	DefaultAgentFPS  = 10
	maxVideoFPS      = 30
)

type FrameRates struct {
	Viewer int
	Agent  int
}

type StreamUse string

const (
	UseViewer StreamUse = ""
	UseAgent  StreamUse = "agent"
)

func parseUse(q map[string][]string) (StreamUse, bool) {
	v := q["use"]
	if len(v) == 0 {
		return UseViewer, true
	}
	u := StreamUse(v[0])
	return u, slices.Contains([]StreamUse{UseViewer, UseAgent}, u)
}

func (r FrameRates) For(u StreamUse) int {
	n, def := r.Viewer, DefaultViewerFPS
	if u == UseAgent {
		n, def = r.Agent, DefaultAgentFPS
	}
	if n < 1 {
		n = def
	}
	return min(n, maxVideoFPS)
}

func (h *Handler) frameRates(ctx context.Context) FrameRates {
	if h.rates == nil {
		return FrameRates{}
	}
	return h.rates(ctx)
}
