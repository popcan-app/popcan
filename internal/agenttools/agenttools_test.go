package agenttools_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func TestUnwired(t *testing.T) {
	d := agenttools.DevicesOr(nil)
	if _, err := d.List(t.Context()); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if err := d.Tap(t.Context(), "a", 0, 1, 1); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := agenttools.WebContentOr(nil).Page(t.Context(), "a", 0, agenttools.PageOptions{}); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := agenttools.SandboxOr(nil).Exec(t.Context(), agenttools.ExecRequest{}); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestValidPackage(t *testing.T) {
	for in, want := range map[string]bool{
		"com.example.app": true, "a.b_1": true, "a": false, "a..b": false, "1a.b": false,
		"a.b;rm": false, "a.b c": false, "": false, "com.example.-x": false,
	} {
		if agenttools.ValidPackage(in) != want {
			t.Errorf("%q", in)
		}
	}
}

func FuzzValidPackage(f *testing.F) {
	f.Add("com.example.app")
	f.Fuzz(func(t *testing.T, s string) {
		if agenttools.ValidPackage(s) && len(s) > 255 {
			t.Fatal("long package accepted")
		}
		_ = agenttools.ValidDeviceID(s)
	})
}
