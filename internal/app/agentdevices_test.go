package app

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/agenttoolstest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

func TestAgentDevicesConformance(t *testing.T) {
	agenttoolstest.Run(t, func(t *testing.T) agenttools.Devices {
		ctx := context.Background()
		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		p := fake.New(time.Now)
		m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
		t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
		d, err := m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Start(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		return agentDevices{m: m}
	})
}
