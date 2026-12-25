package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAPhoneThatHangsHoldsTheOwnerUpOnce(t *testing.T) {
	ad, y, dev, _ := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureReadingModes)
	y.wait = 300 * time.Millisecond
	var asked atomic.Int32
	var hangs atomic.Bool
	hangs.Store(true)
	release := make(chan struct{})
	dev.Handle("a11y.set", func(*deviceapitest.Call) (any, error) {
		asked.Add(1)
		if hangs.Load() {
			<-release
		}
		return deviceapi.A11yState{Mode: "off", Packages: []string{}, ExcludePackages: []string{}}, nil
	})
	settle := func(ctx context.Context) {
		t.Helper()
		if err := ad.m.Do(t.Context(), func(c *deviceapi.Client) error { y.settle(ctx, c); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	gone, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	settle(gone)
	if y.mute.Load() != nil {
		t.Fatal("a call that ended early says nothing of the phone")
	}
	settle(t.Context())
	began := time.Now()
	for range 5 {
		settle(t.Context())
	}
	if d := time.Since(began); d > time.Second {
		t.Fatalf("five calls waited %s", d)
	}
	hangs.Store(false)
	close(release)
	if err := ad.m.Do(t.Context(), func(c *deviceapi.Client) error { return y.set(t.Context(), c) }); err != nil {
		t.Fatal(err)
	}
	if y.mute.Load() != nil {
		t.Fatal("the phone answers again")
	}
	if err := y.s.Set(t.Context(), "a11y.reading", "off"); err != nil {
		t.Fatal(err)
	}
	was := asked.Load()
	settle(t.Context())
	if asked.Load() != was+1 {
		t.Fatal("a change is not told at once any more")
	}
}

func TestAPhoneHeldByAnotherCallHoldsTheOwnerUpOnce(t *testing.T) {
	ad, y, _, _ := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureReadingModes)
	y.wait = 100 * time.Millisecond
	y.mu.Lock()
	defer y.mu.Unlock()
	if err := ad.m.Do(t.Context(), func(c *deviceapi.Client) error { y.settle(t.Context(), c); return nil }); err != nil {
		t.Fatal(err)
	}
	if y.mute.Load() == nil {
		t.Fatal("the next call waits as long")
	}
}
