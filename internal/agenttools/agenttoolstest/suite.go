package agenttoolstest

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func Run(t *testing.T, factory func(t *testing.T) agenttools.Devices) {
	t.Helper()
	t.Run("list", func(t *testing.T) {
		d := factory(t)
		list, err := d.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, dev := range list {
			if !agenttools.ValidDeviceID(dev.ID) {
				t.Fatalf("device id %q", dev.ID)
			}
		}
	})
	t.Run("unknown device", func(t *testing.T) {
		d := factory(t)
		if _, err := d.Screenshot(t.Context(), "no-such-device", 0); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("screenshot: %v", err)
		}
		if err := d.Tap(t.Context(), "no-such-device", 0, 1, 1); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("tap: %v", err)
		}
		if _, err := d.UITree(t.Context(), "no-such-device", 0); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("tree: %v", err)
		}
	})
	t.Run("unknown display", func(t *testing.T) {
		d := factory(t)
		list, err := d.List(t.Context())
		if err != nil || len(list) == 0 {
			t.Skip("no devices")
		}
		if _, err := d.Screenshot(t.Context(), list[0].ID, 9999); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("screenshot: %v", err)
		}
	})
	t.Run("unknown command", func(t *testing.T) {
		d := factory(t)
		list, err := d.List(t.Context())
		if err != nil || len(list) == 0 {
			t.Skip("no devices")
		}
		_, err = d.Shell(t.Context(), list[0].ID, agenttools.Command{ID: "sh", Args: []string{"-c", "id"}})
		if err == nil {
			t.Fatal("free-form shell accepted")
		}
	})
}
