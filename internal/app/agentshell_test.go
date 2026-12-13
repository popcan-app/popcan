package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/terminal"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func TestTerminalRunsWhatTheCatalogLists(t *testing.T) {
	m, _, id := fleetDevice(t, deviceapi.FeatureLogs)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 20 * time.Millisecond}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(context.Background(), w)
	listed, err := terminal.Supported(ctx, ad, id)
	if err != nil || len(listed) == 0 {
		t.Fatal(err, listed)
	}
	args := map[string]map[string]string{
		"pm.list": {"filter": "third-party"}, "resolve-activity": {"package": "com.example.notes"}, "am.force-stop": {"package": "com.example.notes"},
		"pm.clear": {"package": "com.example.notes"}, "logcat": {"lines": "5"}, "ls": {"path": "/sdcard"},
	}
	for _, e := range listed {
		if _, err := terminal.Run(ctx, ad, id, e.ID, args[e.ID], true); err != nil {
			t.Errorf("%s listed but failed: %v", e.ID, err)
		}
	}
	for id2, want := range map[string]string{"wm.size": "Physical size: 1080x2400", "wm.density": "Physical density: 420", "resolve-activity": "com.example.notes/com.example.notes.Main", "pm.list": "package:com.example.notes"} {
		res, err := terminal.Run(ctx, ad, id, id2, args[id2], false)
		if err != nil || res.Output != want {
			t.Errorf("%s: %v %q", id2, err, res.Output)
		}
	}
	for _, e := range terminal.Catalog {
		if strings.Contains(e.ID, "settings") || e.ID == "dumpsys" || e.ID == "getprop" {
			if _, err := terminal.Run(ctx, ad, id, e.ID, map[string]string{"service": "battery", "namespace": "system", "key": "font_scale", "value": "1"}, true); !errors.Is(err, agenttools.ErrUnsupported) && !errors.Is(err, agenttools.ErrInvalid) {
				t.Errorf("%s: %v", e.ID, err)
			}
		}
	}
	if _, err := terminal.Run(ctx, ad, id, "resolve-activity", map[string]string{"package": "com.example.gone"}, false); !errors.Is(err, agenttools.ErrNotFound) || !strings.Contains(err.Error(), "com.example.gone has no launcher activity") {
		t.Fatal(err)
	}
	if _, err := terminal.Run(context.Background(), ad, id, "wm.size", nil, false); !errors.Is(err, agenttools.ErrLease) {
		t.Fatal("shell without a lease", err)
	}
}

func TestLsFollowsAgentData(t *testing.T) {
	m, _, id := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 20 * time.Millisecond, agentData: func(context.Context) bool { return false }}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(context.Background(), w)
	for _, dev := range []string{id, ""} {
		listed, err := ad.ShellCommands(ctx, dev)
		if err != nil || slices.Contains(listed, "ls") {
			t.Fatalf("%q: %v %v", dev, err, listed)
		}
	}
	if _, err := terminal.Run(ctx, ad, id, "ls", map[string]string{"path": "/sdcard"}, false); !errors.Is(err, agenttools.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := ad.Shell(ctx, id, agenttools.Command{ID: "ls", Args: []string{"/sdcard"}}); !errors.Is(err, agenttools.ErrDenied) || !strings.Contains(err.Error(), "Privacy") {
		t.Fatal(err)
	}
	ad.agentData = func(context.Context) bool { return true }
	if listed, _ := ad.ShellCommands(ctx, id); !slices.Contains(listed, "ls") {
		t.Fatal(listed)
	}
}
