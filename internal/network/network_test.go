package network

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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
	s, err := New(ctx, st.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	var changes []string
	s.Watch(func(d string) { changes = append(changes, d) })
	ca, err := s.CA(ctx, "d1")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s.CA(ctx, "d1")
	if ca != again {
		t.Fatal("ca not cached")
	}
	rot, _ := s.RotateCA(ctx, "d1")
	if rot.Fingerprint() == ca.Fingerprint() {
		t.Fatal("rotate kept the key")
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "bad name"}); !errors.Is(err, ErrPackage) {
		t.Fatal("bad package accepted")
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.shop", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenWindow("d1", "com.example.shop", "L1", time.Minute); !errors.Is(err, ErrLease) {
		t.Fatal("a lease the server did not issue opened a window", err)
	}
	s.Holds = func(device, pkg, lease string) bool {
		return device == "d1" && pkg == "com.example.shop" && lease == "L1"
	}
	if _, err := s.OpenWindow("d1", "com.example.shop", "L2", time.Minute); !errors.Is(err, ErrLease) {
		t.Fatal("a lease that does not hold the app opened a window", err)
	}
	w, err := s.OpenWindow("d1", "com.example.shop", "L1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Pol.Decide("d1", "com.example.shop", "h").Decrypt {
		t.Fatal("window")
	}
	if s.CloseWindow("d2", w.ID) == nil {
		t.Fatal("closed a window of another device")
	}
	s.LeaseEnded("d1", "L1")
	if s.Pol.Decide("d1", "com.example.shop", "h").Decrypt {
		t.Fatal("lease end kept window")
	}
	s2, _ := New(ctx, st.Q, time.Now)
	if s2.Pol.Get("d1", "com.example.shop").Mode != traffic.Task {
		t.Fatal("policy not persisted")
	}
	_ = s.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.shop", Mode: traffic.Never})
	s3, _ := New(ctx, st.Q, time.Now)
	if l := s3.Pol.List("d1"); len(l) != 1 || l[0].Mode != traffic.Never || l[0].Consent {
		t.Fatal("never not persisted", l)
	}
	if c := s3.Capture(ctx, "d1", "com.example.shop"); c.State != CaptureOwner || !c.Own {
		t.Fatalf("owner's never: %+v", c)
	}
	if err := s.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.shop", Mode: traffic.Inherit}); err != nil {
		t.Fatal(err)
	}
	s4, _ := New(ctx, st.Q, time.Now)
	if got := s4.Pol.Get("d1", "com.example.shop"); !got.Default || got.Mode != traffic.Always || len(s4.Pol.List("d1")) != 0 {
		t.Fatalf("inherit: %+v", got)
	}
	if len(changes) < 4 {
		t.Fatalf("changes %v", changes)
	}
}

func TestCaptureDefault(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	s, err := New(ctx, st.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	var changes []string
	s.Watch(func(d string) { changes = append(changes, d) })
	if c := s.Capture(ctx, "d1", "lt.example.app"); c.State != CaptureRestart || c.Own || c.Mode != traffic.Always {
		t.Fatalf("default before the device trusts the CA: %+v", c)
	}
	ca, err := s.CA(ctx, "d1")
	if err != nil {
		t.Fatal(err)
	}
	s.NoteSystemCA("d1", strings.ToLower(ca.Fingerprint()))
	if !s.DefaultOn(ctx, "d1") || s.Capture(ctx, "d1", "lt.example.app").State != CaptureOn {
		t.Fatal("default with a system CA")
	}
	s.NoteSystemCA("d1", strings.ToLower(ca.Fingerprint()))
	if len(changes) != 1 || changes[0] != "d1" {
		t.Fatalf("the same CA must not re-plan: %v", changes)
	}
	if _, err := s.RotateCA(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if s.DefaultOn(ctx, "d1") {
		t.Fatal("a rotated CA is not the one the device trusts")
	}
	s.SetDefault(false)
	if c := s.Capture(ctx, "d1", "lt.example.app"); c.State != CaptureGlobal || c.Default != traffic.Never {
		t.Fatalf("switched off: %+v", c)
	}
	if changes[len(changes)-1] != "" {
		t.Fatal("the switch re-plans every device")
	}
}
