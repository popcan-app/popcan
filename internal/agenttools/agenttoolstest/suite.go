package agenttoolstest

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func Run(t *testing.T, factory func(t *testing.T) agenttools.Devices) {
	t.Helper()
	t.Run("status", func(t *testing.T) {
		d := factory(t)
		st, err := d.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if st.State == "" {
			t.Fatal("empty device state")
		}
	})
	t.Run("unknown display", func(t *testing.T) {
		d := factory(t)
		st, err := d.Status(t.Context())
		if err != nil || len(st.Displays) == 0 {
			t.Skip("no displays")
		}
		if _, err := d.Screenshot(t.Context(), 9999); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("screenshot: %v", err)
		}
		if err := d.Tap(t.Context(), 9999, 1, 1); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("tap: %v", err)
		}
		if _, err := d.UITree(t.Context(), 9999); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("tree: %v", err)
		}
	})
	t.Run("unknown command", func(t *testing.T) {
		d := factory(t)
		_, err := d.Shell(t.Context(), agenttools.Command{ID: "sh", Args: []string{"-c", "id"}})
		if err == nil {
			t.Fatal("free-form shell accepted")
		}
	})
}
