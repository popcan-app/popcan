package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/traffic"
)

type agentTraffic struct {
	*traffic.Ring
	settings *settings.Store
}

func (t agentTraffic) Visible(ctx context.Context) bool {
	return t.settings == nil || t.settings.Bool(ctx, "privacy.agentData")
}
