package apppolicy

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
)

func TestAgentsAllowed(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, func() time.Time { return time.Unix(1_700_000_000, 0) })
	ctx := t.Context()
	if ok, err := s.AgentsAllowed(ctx, "com.example.bank"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.SetAgentsAllowed(ctx, "com.example.bank", false); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank"); ok {
		t.Fatal("still allowed")
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank@10"); ok {
		t.Fatal("base block must inherit to profile")
	}
	if b, _ := s.Blocked(ctx); !b["com.example.bank"] || len(b) != 1 {
		t.Fatal(b)
	}
	if err := s.SetAgentsAllowed(ctx, "com.example.bank@10", true); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank@10"); !ok {
		t.Fatal("profile allow override failed")
	}
	if err := s.SetAgentsAllowed(ctx, "com.example.bank", true); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank"); !ok {
		t.Fatal("not allowed again")
	}
	if err := s.SetAgentsAllowed(ctx, "com.example.bank@10", false); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank@10"); ok {
		t.Fatal("profile target still allowed")
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank"); !ok {
		t.Fatal("profile rule leaked to primary user")
	}
	if ok, _ := s.AgentsAllowed(ctx, "com.example.bank@11"); !ok {
		t.Fatal("profile rule leaked to another profile")
	}
	for _, bad := range []string{"", "../x", "com.example.\u202ea", "com.example.a@", "com.example.a@0", "com.example.a@01", "com.example.a@1000"} {
		if err := s.SetAgentsAllowed(ctx, bad, false); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
		if _, err := s.AgentsAllowed(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}
