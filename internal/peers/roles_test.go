package peers

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func joinOnce(t *testing.T, main, member *Service) {
	t.Helper()
	ctx := context.Background()
	tok, err := main.NewToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a, err := member.Join(ctx, tok.Text, main.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, member, a.ID, "compare")
	p := waitPending(t, main)
	if err := main.Decide(ctx, p.ID, true, p.Fingerprint); err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, member, a.ID, "joined", "failed"); s.State != "joined" {
		t.Fatalf("%+v", s)
	}
	waitClosed(t, main)
}

func roleOf(t *testing.T, s *Service, server string) string {
	t.Helper()
	list, err := s.Servers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range list {
		if v.ID == server {
			return v.Role
		}
	}
	return ""
}

func TestOneMainPerServer(t *testing.T) {
	ctx := context.Background()
	home, office, evil := newService(t, "Home"), newService(t, "Office"), newService(t, "Evil")
	joinOnce(t, home, office)

	tok, err := evil.NewToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := office.Join(ctx, tok.Text, evil.Addr().String()); !errors.Is(err, ErrRole) {
		t.Fatalf("second main: %v", err)
	}
	if _, err := office.NewToken(ctx); !errors.Is(err, ErrRole) {
		t.Fatalf("a member showed a token: %v", err)
	}
	other, err := home.NewToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Join(ctx, tok.Text, evil.Addr().String()); !errors.Is(err, ErrRole) {
		t.Fatalf("a main joined another main: %v", err)
	}
	if roleOf(t, office, home.ID()) != RoleMain || roleOf(t, office, evil.ID()) != "" {
		t.Fatal("roster changed")
	}
	if err := home.RevokeToken(other.ID); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertKeepsRoles(t *testing.T) {
	ctx := context.Background()
	home, office := newService(t, "Home"), newService(t, "Office")
	joinOnce(t, home, office)
	if n, err := office.q.PutServer(ctx, db.PutServerParams{PublicKey: home.PublicKey(), Name: "Home", Role: RoleMember, Epoch: 9}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if roleOf(t, office, home.ID()) != RoleMain {
		t.Fatal("an upsert turned the main server into a member")
	}
}

func TestApprovalReportsAFailedAccept(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	main, err := New(ctx, st.Q, Options{
		Name:   func(context.Context) string { return "Home" },
		Listen: func(context.Context) string { return "127.0.0.1:0" },
		Now:    clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = main.Close() })
	member := newService(t, "Office")
	tok, _ := main.NewToken(ctx)
	a, _ := member.Join(ctx, tok.Text, main.Addr().String())
	waitState(t, member, a.ID, "compare")
	p := waitPending(t, main)
	mu.Lock()
	now = now.Add(TokenTTL + time.Minute)
	mu.Unlock()
	if err := main.Decide(ctx, p.ID, true, p.Fingerprint); !errors.Is(err, ErrExpired) {
		t.Fatalf("an approval of an expired token reported %v", err)
	}
	if s, _ := main.Servers(ctx); len(s) != 0 {
		t.Fatal("stored")
	}
	if f := waitState(t, member, a.ID, "failed", "joined"); f.Reason != "expired" {
		t.Fatalf("%+v", f)
	}
}
