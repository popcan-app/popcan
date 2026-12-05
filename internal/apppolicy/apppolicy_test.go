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
	if ok, err := s.AgentsAllowed(ctx, "d1", "com.example.bank"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.SetAgentsAllowed(ctx, "d1", "com.example.bank", false); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentsAllowed(ctx, "d1", "com.example.bank"); ok {
		t.Fatal("still allowed")
	}
	if ok, _ := s.AgentsAllowed(ctx, "d2", "com.example.bank"); !ok {
		t.Fatal("rule leaked to another device")
	}
	if b, _ := s.Blocked(ctx, "d1"); !b["com.example.bank"] || len(b) != 1 {
		t.Fatal(b)
	}
	if err := s.SetAgentsAllowed(ctx, "d1", "com.example.bank", true); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AgentsAllowed(ctx, "d1", "com.example.bank"); !ok {
		t.Fatal("not allowed again")
	}
	for _, bad := range [][2]string{{"", "com.example.a"}, {"d1", ""}, {"d1", "../x"}, {"d1", "com.example.\u202ea"}} {
		if err := s.SetAgentsAllowed(ctx, bad[0], bad[1], false); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
		if _, err := s.AgentsAllowed(ctx, bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}
