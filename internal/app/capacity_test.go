package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

func TestParallelJobsFollowTheOwnersSettingAndThePhone(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	c := e.a.Capacity
	if c.Limit() != capacity.Unknown || c.Status().Setting != capacity.Auto {
		t.Fatalf("%d %+v", c.Limit(), c.Status())
	}
	if err := e.a.Settings.Set(ctx, capacity.Setting, "2"); err != nil {
		t.Fatal(err)
	}
	if c.Limit() != 2 || capacity.Half(c.Limit()) != 1 {
		t.Fatal(c.Limit())
	}
	if err := e.a.Settings.Set(ctx, capacity.Setting, "6"); err == nil {
		t.Fatal("six jobs at once were taken")
	}
	if err := e.a.Settings.Reset(ctx, capacity.Setting); err != nil {
		t.Fatal(err)
	}
	if c.Limit() != capacity.Unknown {
		t.Fatal(c.Limit())
	}
	if _, err := e.a.Fleet.Update(ctx, fleet.UpdateInput{Resources: &devices.Resources{CPUMillis: 2000, MemoryMiB: 3072}}); err != nil {
		t.Fatal(err)
	}
	if c.Check(ctx); c.Status().PhoneMiB != 3072 {
		t.Fatalf("%+v", c.Status())
	}
}

func TestTheHostIsLookedAtWhileThePhoneIsWired(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	starting := &App{}
	seen := make(chan int)
	go func() {
		for range 100 {
			starting.phoneMiB(t.Context())
		}
		seen <- starting.phoneMiB(t.Context())
	}()
	starting.phoneOf.Store(e.a.Fleet)
	<-seen
	if got, want := starting.phoneMiB(t.Context()), e.a.Fleet.MemoryMiB(t.Context()); got != want {
		t.Fatal(got, want)
	}
}
