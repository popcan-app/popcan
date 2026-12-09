package network

import (
	"context"
	"errors"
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
	if len(s3.Pol.List("d1")) != 0 {
		t.Fatal("never not persisted")
	}
	if len(changes) < 4 {
		t.Fatalf("changes %v", changes)
	}
}
