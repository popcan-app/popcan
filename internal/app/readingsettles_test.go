package app

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestTheOwnersNextReadHasTheNewReadingMode(t *testing.T) {
	ad, y, dev, _ := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls, deviceapi.FeatureReadingModes)
	var mode atomic.Value
	mode.Store("")
	dev.Handle("a11y.set", func(c *deviceapitest.Call) (any, error) {
		var p struct {
			Mode string `json:"mode"`
		}
		err := json.Unmarshal(c.Params, &p)
		mode.Store(p.Mode)
		return deviceapi.A11yState{Mode: p.Mode}, err
	})
	a := &App{a11y: y, Settings: y.s}
	owner := api.WithPrincipal(t.Context(), auth.Principal{Kind: "owner"})
	for _, want := range []string{"off", "hidden", "visible"} {
		if err := y.s.Set(t.Context(), "a11y.reading", want); err != nil {
			t.Fatal(err)
		}
		if err := ad.m.Do(owner, func(c *deviceapi.Client) error {
			as, err := a.phoneAs(owner, c)
			if err == nil && as.Agent() {
				t.Error("the owner became an agent")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got := mode.Load(); got != want {
			t.Fatalf("read with mode %q, want %q", got, want)
		}
	}
}

func TestABusyPhoneDoesNotHoldTheOwnerUp(t *testing.T) {
	ad, y, _, log := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureReadingModes)
	y.mu.Lock()
	defer y.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := ad.m.Do(ctx, func(c *deviceapi.Client) error { y.settle(ctx, c); return nil }); err != nil {
		t.Fatal(err)
	}
	if l := log.take(); len(l) != 0 {
		t.Fatal(l)
	}
}
