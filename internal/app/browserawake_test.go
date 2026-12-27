package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func TestTheBrowserStaysAwakeWhenALeaseEnds(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	e.dev.Update(func(s *deviceapitest.State) {
		s.Packages = append(s.Packages, deviceapi.Package{Package: agenttools.Browser}, deviceapi.Package{Package: "com.example.notes"})
	})
	e.a.Slots.SetBudget(slots.DefaultProfile(0, 0))
	w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.Works.Acquire(ctx, w, work.Need{Own: true, Apps: []string{agenttools.Browser, "com.example.notes"}}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	e.a.Works.Release(w)
	e.until("the end of the lease", func() bool { return slices.Contains(e.dev.Calls(), "apps.freeze") })
	e.dev.Update(func(s *deviceapitest.State) {
		if !s.Frozen["com.example.notes"] || s.Frozen[agenttools.Browser] {
			t.Errorf("%v", s.Frozen)
		}
	})
	if err := (agentDevices{}).FreezeApp(ctx, agenttools.Browser, 0, true); !errors.Is(err, agenttools.ErrDenied) {
		t.Error(err)
	}
}
