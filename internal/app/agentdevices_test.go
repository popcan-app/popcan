package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/agenttoolstest"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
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

func TestAgentDevicesHonourAppPolicy(t *testing.T) {
	ctx := t.Context()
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
	pol := apppolicy.New(st.Q, time.Now)
	ad := agentDevices{m: m, policy: pol}
	if _, err := ad.Screenshot(ctx, d.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := pol.SetAgentsAllowed(ctx, d.ID, "com.example.notes", false); err != nil {
		t.Fatal(err)
	}
	if err := ad.LaunchApp(ctx, d.ID, 0, "com.example.notes"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("launch: %v", err)
	}
	if err := (agentDevices{m: m}).LaunchApp(ctx, d.ID, 0, "com.example.notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.Screenshot(ctx, d.ID, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("screenshot: %v", err)
	}
	if _, err := ad.UITree(ctx, d.ID, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("tree: %v", err)
	}
	if err := ad.Tap(ctx, d.ID, 0, 10, 10); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("tap: %v", err)
	}
	if err := ad.Text(ctx, d.ID, 5, "secret"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("text on another display: %v", err)
	}
	if err := ad.Act(ctx, d.ID, 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"}); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("act: %v", err)
	}
	p.Device(d.ID).Handle("tasks.list", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	if err := ad.Key(ctx, d.ID, 0, "back"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("unknown top must deny: %v", err)
	}
	if err := pol.SetAgentsAllowed(ctx, d.ID, "com.example.notes", true); err != nil {
		t.Fatal(err)
	}
	if err := ad.Key(ctx, d.ID, 0, "back"); err != nil {
		t.Fatal(err)
	}
}
