package peers

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
)

func newService(t *testing.T, name string) *Service {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s, err := New(ctx, st.Q, Options{
		Name:   func(context.Context) string { return name },
		Listen: func(context.Context) string { return "127.0.0.1:0" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func waitState(t *testing.T, s *Service, id string, want ...string) Attempt {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a, err := s.Attempt(id)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(want, a.State) {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("attempt never reached %v", want)
	return Attempt{}
}

func waitPending(t *testing.T, s *Service) Pending {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p := s.Pending(); len(p) == 1 {
			return p[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pending join")
	return Pending{}
}

func waitClosed(t *testing.T, s *Service) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); s.Addr() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the join port stayed open without a live token")
		}
	}
}

func TestJoinAccepted(t *testing.T) {
	ctx := context.Background()
	main, member := newService(t, "Home"), newService(t, "Office")
	tok, err := main.NewToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a, err := member.Join(ctx, tok.Text, main.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := main.Decide(ctx, "nope", true, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	cmp := waitState(t, member, a.ID, "compare", "failed")
	p := waitPending(t, main)
	if cmp.State != "compare" || cmp.Fingerprint != p.Fingerprint || len(p.Emoji) != 4 || cmp.Emoji[0] != p.Emoji[0] {
		t.Fatalf("sas mismatch: %+v vs %+v", cmp, p)
	}
	if p.Name != "Office" || p.Server != member.ID() {
		t.Fatalf("pending %+v", p)
	}
	if err := main.Decide(ctx, p.ID, true, p.Fingerprint); err != nil {
		t.Fatal(err)
	}
	done := waitState(t, member, a.ID, "joined", "failed")
	if done.State != "joined" || done.MainName != "Home" {
		t.Fatalf("%+v", done)
	}
	ms, _ := main.Servers(ctx)
	js, _ := member.Servers(ctx)
	if len(ms) != 1 || ms[0].Role != RoleMember || ms[0].ID != member.ID() || ms[0].Epoch != 1 {
		t.Fatalf("main roster %+v", ms)
	}
	if len(js) != 1 || js[0].Role != RoleMain || js[0].ID != main.ID() {
		t.Fatalf("member roster %+v", js)
	}
	waitClosed(t, main)
	if _, err := main.NewToken(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := member.Join(ctx, tok.Text, main.Addr().String())
	if f := waitState(t, member, again.ID, "failed"); f.Reason != "invalid" {
		t.Fatalf("reuse: %+v", f)
	}
	if err := main.Remove(ctx, member.ID()); err != nil || main.Remove(ctx, member.ID()) == nil {
		t.Fatal("remove")
	}
}

func TestJoinDeclinedKeepsToken(t *testing.T) {
	ctx := context.Background()
	main, member := newService(t, "Home"), newService(t, "Office")
	tok, _ := main.NewToken(ctx)
	a, _ := member.Join(ctx, tok.Text, main.Addr().String())
	waitState(t, member, a.ID, "compare")
	p := waitPending(t, main)
	_ = main.Decide(ctx, p.ID, false, "")
	if f := waitState(t, member, a.ID, "failed", "joined"); f.Reason != "declined" {
		t.Fatalf("%+v", f)
	}
	if s, _ := main.Servers(ctx); len(s) != 0 {
		t.Fatal("declined server stored")
	}
	if err := main.RevokeToken(tok.ID); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, main)
	_, _ = main.NewToken(ctx)
	b, _ := member.Join(ctx, tok.Text, main.Addr().String())
	if f := waitState(t, member, b.ID, "failed"); f.Reason != "invalid" {
		t.Fatalf("revoked: %+v", f)
	}
}

func TestJoinWrongServerKey(t *testing.T) {
	ctx := context.Background()
	main, impostor, member := newService(t, "Home"), newService(t, "Evil"), newService(t, "Office")
	tok, _ := main.NewToken(ctx)
	_, _ = impostor.NewToken(ctx)
	a, _ := member.Join(ctx, tok.Text, impostor.Addr().String())
	if f := waitState(t, member, a.ID, "failed", "compare"); f.State != "failed" || f.Reason != "unreachable" {
		t.Fatalf("%+v", f)
	}
	if len(impostor.Pending()) != 0 {
		t.Fatal("impostor saw a join")
	}
}

func TestJoinInputErrors(t *testing.T) {
	ctx := context.Background()
	s := newService(t, "Home")
	if _, err := s.Join(ctx, "popcan-join:zz", ""); err == nil {
		t.Fatal("bad token accepted")
	}
	tok, _ := s.NewToken(ctx)
	if _, err := s.Join(ctx, tok.Text, ""); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("no route: %v", err)
	}
	if s.Decide(ctx, "nope", true, "") == nil || s.RevokeToken("zz") == nil {
		t.Fatal("unknown ids accepted")
	}
	if _, err := s.Attempt("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal("attempt")
	}
	if len(s.ID()) != 62 {
		t.Fatal(s.ID())
	}
}

func TestJoinReturnsSnapshotWhileRunning(t *testing.T) {
	ctx := context.Background()
	main := newService(t, "Home")
	tok, _ := main.NewToken(ctx)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := l.Addr().String()
	_ = l.Close()
	for range 5 {
		member := newService(t, "Office")
		a, err := member.Join(ctx, tok.Text, dead)
		if err != nil {
			t.Fatal(err)
		}
		_ = member.Close()
		if a.State != "connecting" {
			t.Fatalf("%+v", a)
		}
	}
}
