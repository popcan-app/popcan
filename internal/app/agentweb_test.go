package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/webcontent"
)

func fleetDevice(t *testing.T, features ...string) (*fleet.Manager, *deviceapitest.Server) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, features...)
		return s
	})
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	if _, err := m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return m, p.Device(fleet.PhoneID)
}

func TestAgentWebOverFleet(t *testing.T) {
	t.Parallel()
	m, srv := fleetDevice(t, "web", "logs")
	srv.Handle("web.pages", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"pages": []map[string]any{{"page": "chrome_devtools_remote/A1", "kind": "chromium", "title": "Shop\u202e", "url": "https://shop.example.com/", "display": 0, "visible": true}}}, nil
	})
	srv.Handle("web.snapshot", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"page": "chrome_devtools_remote/A1", "url": "https://shop.example.com/", "title": "Shop", "format": "markdown", "content": "# Shop\n"}, nil
	})
	srv.Handle("logs.read", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"entries": []map[string]any{{"time": 1, "pid": 2, "level": "E", "tag": "app", "message": "line one\nline two\u2066"}}}, nil
	})
	web := webcontent.New(m)
	ctx := t.Context()
	pages, err := web.Pages(ctx, nil)
	if err != nil || len(pages) != 1 || pages[0].Title != "Shop" {
		t.Fatal(err, pages)
	}
	p, err := web.Page(ctx, 0, agenttools.PageOptions{Format: "markdown"})
	if err != nil || p.Markdown != "# Shop" {
		t.Fatal(err, p)
	}
	logs, err := agentLogs{m: m}.Read(ctx, agenttools.LogQuery{Level: "W", Max: 5000})
	if err != nil || len(logs.Entries) != 1 || logs.Entries[0].Message != "line one line two" {
		t.Fatal(err, logs)
	}
	if _, err := (agentLogs{m: m}).Read(ctx, agenttools.LogQuery{Package: "; reboot"}); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := (agentLogs{m: m}).Read(ctx, agenttools.LogQuery{Level: "trace"}); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
	for _, c := range srv.Calls() {
		if strings.HasPrefix(c, "web.eval") {
			t.Fatal("eval called")
		}
	}
}

func TestAgentWebNeedsFeatures(t *testing.T) {
	t.Parallel()
	m, _ := fleetDevice(t)
	if _, err := webcontent.New(m).Pages(t.Context(), nil); !errors.Is(err, agenttools.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := (agentLogs{m: m}).Read(t.Context(), agenttools.LogQuery{}); !errors.Is(err, agenttools.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestAgentWebWiredInServer(t *testing.T) {
	t.Parallel()
	a, err := Build(context.Background(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if w, ok := a.Agents.WebContent.(leasedWeb); !ok || w.dev.works == nil {
		t.Fatal("web content not wired behind leases")
	}
	if _, ok := a.Agents.WebContent.(leasedWeb).inner.(*webcontent.Service); !ok {
		t.Fatal("web content not wired")
	}
	if l, ok := a.Agents.Logs.(leasedLogs); !ok || l.dev.works == nil {
		t.Fatal("logs not wired behind leases")
	}
	if d, ok := a.Agents.Devices.(agentDevices); !ok || d.works == nil {
		t.Fatal("devices not wired behind leases")
	}
	for _, name := range []string{"web_pages", "web_page", "web_navigate", "device_logs"} {
		if _, ok := a.Agents.Box.Find(name); !ok {
			t.Fatal(name)
		}
	}
}
