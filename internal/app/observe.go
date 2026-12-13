package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/traffic"
)

type agentTraffic struct {
	*traffic.Ring
	settings *settings.Store
	net      *network.Service
}

func (t agentTraffic) Visible(ctx context.Context) bool {
	return t.settings == nil || t.settings.Bool(ctx, "privacy.agentData")
}

func (t agentTraffic) Capture(ctx context.Context, device, pkg string) toolbox.AppCapture {
	if t.net == nil {
		return toolbox.AppCapture{State: network.CaptureOn}
	}
	c := t.net.Capture(ctx, device, pkg)
	return toolbox.AppCapture{State: c.State, Pinned: c.Pinned}
}

func (t agentTraffic) Replay(ctx context.Context, work string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
	if t.net == nil {
		return traffic.Flow{}, traffic.ErrReplayOff
	}
	return t.net.Replay(ctx, work, id, ch)
}
