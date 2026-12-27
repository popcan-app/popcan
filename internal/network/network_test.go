package network

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestService(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	s, err := New(ctx, st, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	s.Watch(func() { changes++ })
	ca, err := s.CA(ctx)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s.CA(ctx)
	if ca != again {
		t.Fatal("ca not cached")
	}
	rot, _ := s.RotateCA(ctx)
	if rot.Fingerprint() == ca.Fingerprint() {
		t.Fatal("rotate kept the key")
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: "bad name"}); !errors.Is(err, ErrPackage) {
		t.Fatal("bad package accepted")
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop@10", Mode: traffic.Never}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenWindow(ctx, "com.example.shop", "L1", time.Minute); !errors.Is(err, ErrLease) {
		t.Fatal("a lease the server did not issue opened a window", err)
	}
	s.Holds = func(pkg, lease string) bool {
		return pkg == "com.example.shop" && lease == "L1"
	}
	if _, err := s.OpenWindow(ctx, "com.example.shop", "L2", time.Minute); !errors.Is(err, ErrLease) {
		t.Fatal("a lease that does not hold the app opened a window", err)
	}
	_, err = s.OpenWindow(ctx, "com.example.shop", "L1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Pol.Decide("com.example.shop", "h").Decrypt {
		t.Fatal("window")
	}
	if s.CloseWindow("other") == nil {
		t.Fatal("closed unknown window")
	}
	s.LeaseEnded("L1")
	if s.Pol.Decide("com.example.shop", "h").Decrypt {
		t.Fatal("lease end kept window")
	}
	s2, _ := New(ctx, st, time.Now)
	if s2.Pol.Get("com.example.shop").Mode != traffic.Task || s2.Pol.Get("com.example.shop@10").Mode != traffic.Never {
		t.Fatal("policy not persisted")
	}
	_ = s.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop", Mode: traffic.Never})
	_ = s.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop@10", Mode: traffic.Inherit})
	s3, _ := New(ctx, st, time.Now)
	if l := slices.DeleteFunc(s3.Pol.List(), func(p traffic.AppPolicy) bool { return traffic.Private(p.Package) }); len(l) != 1 || l[0].Mode != traffic.Never || l[0].Consent {
		t.Fatal("never not persisted", l)
	}
	if c := s3.Capture(ctx, "com.example.shop"); c.State != CaptureOwner || !c.Own {
		t.Fatalf("owner's never: %+v", c)
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: "com.example.shop", Mode: traffic.Inherit}); err != nil {
		t.Fatal(err)
	}
	s4, _ := New(ctx, st, time.Now)
	if got := s4.Pol.Get("com.example.shop"); !got.Default || got.Mode != traffic.Always || len(s4.Pol.List()) != len(deviceapi.BundledPackages) {
		t.Fatalf("inherit: %+v", got)
	}
	if changes < 4 {
		t.Fatalf("changes %d", changes)
	}
}

func TestCaptureDefault(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	s, err := New(ctx, st, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	s.Watch(func() { changes++ })
	if c := s.Capture(ctx, "lt.example.app"); c.State != CaptureRestart || c.Own || c.Mode != traffic.Always || s.DeviceCapture(ctx) != CaptureRestart {
		t.Fatalf("default before the device trusts the CA: %+v", c)
	}
	if _, err := s.OpenWindow(ctx, "lt.example.app", "", time.Minute); !errors.Is(err, ErrRestart) {
		t.Fatal("a window for the default before the device trusts the CA", err)
	}
	s.NoteSystemCA("", false)
	if s.Capture(ctx, "lt.example.app").State != CaptureUnsupported || s.DeviceCapture(ctx) != CaptureUnsupported {
		t.Fatal("an image without caCerts must not promise a restart")
	}
	ca, err := s.CA(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.NoteSystemCA(strings.ToLower(ca.Fingerprint()), true)
	if !s.DefaultOn(ctx) || s.Capture(ctx, "lt.example.app").State != CaptureOn || s.DeviceCapture(ctx) != CaptureOn {
		t.Fatal("default with a system CA")
	}
	if _, err := s.OpenWindow(ctx, "lt.example.app", "", time.Minute); err != nil {
		t.Fatal(err)
	}
	s.NoteSystemCA(strings.ToLower(ca.Fingerprint()), true)
	if changes != 3 {
		t.Fatalf("the same CA must not re-plan: %d", changes)
	}
	if _, err := s.RotateCA(ctx); err != nil {
		t.Fatal(err)
	}
	if s.DefaultOn(ctx) || s.DeviceCapture(ctx) != CaptureRestart {
		t.Fatal("a rotated CA is not the one the device trusts")
	}
	if c := s.Capture(ctx, traffic.Browser+"@10"); c.State != CaptureBrowser || c.Own || c.Default != traffic.Never {
		t.Fatalf("the browser is not read by default: %+v", c)
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: traffic.Browser, Mode: traffic.Always, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if c := s.Capture(ctx, traffic.Browser); c.State != CaptureOn || !c.Own || c.Default != traffic.Never {
		t.Fatalf("the owner's choice for the browser: %+v", c)
	}
	s.SetDefault(false)
	if s.DeviceCapture(ctx) != CaptureGlobal {
		t.Fatal("switched off device")
	}
	if c := s.Capture(ctx, "lt.example.app"); c.State != CaptureGlobal || c.Default != traffic.Never {
		t.Fatalf("switched off: %+v", c)
	}
	if changes < 5 {
		t.Fatalf("changes %d", changes)
	}
}
