package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
)

func newSvc(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	s, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Unix(1_800_000_000, 0)
	return New(s.Q, func() time.Time { return now }), &now
}

func TestSetupLoginLogout(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	tok, err := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(ctx, "pcu_wrong", "Me", "correct horse battery", ""); !errors.Is(err, ErrBadToken) {
		t.Fatalf("wrong token: %v", err)
	}
	if _, err := s.Setup(ctx, tok, "Me", "short", ""); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak: %v", err)
	}
	sess, err := s.Setup(ctx, tok, "Me", "correct horse battery", "ua")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(ctx, tok, "Me", "correct horse battery", ""); !errors.Is(err, ErrOwnerExists) {
		t.Fatalf("replay: %v", err)
	}
	if p, err := s.Authenticate(ctx, sess); err != nil || p.Kind != "owner" {
		t.Fatalf("auth: %v", err)
	}
	if _, err := s.Login(ctx, "wrong password!!", ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("bad login: %v", err)
	}
	s2, err := s.Login(ctx, "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Logout(ctx, s2)
	if _, err := s.Authenticate(ctx, s2); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("logged out session still valid")
	}
	*now = now.Add(31 * 24 * time.Hour)
	if _, err := s.Authenticate(ctx, sess); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("expired session still valid")
	}
}

func TestSetupTokenExpires(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	tok, _ := s.NewSetupToken(ctx, PurposeSetup, time.Minute)
	*now = now.Add(2 * time.Minute)
	if _, err := s.Setup(ctx, tok, "Me", "correct horse battery", ""); !errors.Is(err, ErrBadToken) {
		t.Fatalf("expired token: %v", err)
	}
}

func TestRecoverRevokesSessions(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	tok, _ := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	old, _ := s.Setup(ctx, tok, "Me", "correct horse battery", "")
	rec, _ := s.NewSetupToken(ctx, PurposeRecover, time.Hour)
	if _, err := s.Recover(ctx, tok, "another long password", ""); !errors.Is(err, ErrBadToken) {
		t.Fatal("setup token used for recovery")
	}
	if _, err := s.Recover(ctx, rec, "another long password", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, old); err == nil {
		t.Fatal("old session survived recovery")
	}
	if _, err := s.Login(ctx, "another long password", ""); err != nil {
		t.Fatal(err)
	}
}

func TestRateLimit(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	tok, _ := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	_, _ = s.Setup(ctx, tok, "Me", "correct horse battery", "")
	for range maxFailures {
		_, _ = s.Login(ctx, "nope nope nope", "")
	}
	if _, err := s.Login(ctx, "correct horse battery", ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("not limited: %v", err)
	}
	*now = now.Add(failWindow + time.Second)
	if _, err := s.Login(ctx, "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
}

func TestAPITokenScopes(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	id, tok, err := s.CreateAPIToken(ctx, "cli", []string{"devices.*"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Authenticate(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Can("devices.read") || p.Can("settings.write") {
		t.Fatalf("scopes wrong: %+v", p)
	}
	_ = s.RevokeAPIToken(ctx, id)
	if _, err := s.Authenticate(ctx, tok); err == nil {
		t.Fatal("revoked token works")
	}
	if _, err := s.Authenticate(ctx, "garbage"); err == nil {
		t.Fatal("garbage token works")
	}
}

func FuzzCheckPassword(f *testing.F) {
	h, _ := HashPassword("correct horse battery")
	f.Add(h, "x")
	f.Add("$argon2id$v=19$m=1,t=1,p=1$$", "")
	f.Fuzz(func(t *testing.T, enc, pw string) {
		_ = CheckPassword(enc, pw)
	})
}

func TestSignedInAt(t *testing.T) {
	s, now := newSvc(t)
	ctx := context.Background()
	tok, _ := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	sess, err := s.Setup(ctx, tok, "Owner", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	at, err := s.SignedInAt(ctx, sess)
	if err != nil || at.Unix() != now.Unix() {
		t.Fatalf("%v %v", at, err)
	}
	for _, bad := range []string{"", "pc_x", "pcs_unknown"} {
		if _, err := s.SignedInAt(ctx, bad); err == nil {
			t.Errorf("SignedInAt(%q) ok", bad)
		}
	}
}

func TestAutonomousTokens(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	id, tok, err := s.CreateAPIToken(ctx, "cron", []string{"mcp.use"})
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true, false} {
		if err := s.MarkAutonomous(ctx, id, on); err != nil {
			t.Fatal(err)
		}
		if p, err := s.Authenticate(ctx, tok); err != nil || p.Autonomous != on {
			t.Fatalf("%+v %v", p, err)
		}
	}
	_ = s.RevokeAPIToken(ctx, id)
	for _, gone := range []string{id, "tok_none"} {
		if err := s.MarkAutonomous(ctx, gone, true); !errors.Is(err, ErrBadToken) {
			t.Fatalf("%s: %v", gone, err)
		}
	}
}

func TestTokensWhoseClientShowsCards(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	id, tok, err := s.CreateAPIToken(ctx, "chat", []string{"mcp.use"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Authenticate(ctx, tok); p.Cards {
		t.Fatal("a new token is trusted with cards")
	}
	for _, on := range []bool{true, false} {
		if err := s.MarkCards(ctx, id, on); err != nil {
			t.Fatal(err)
		}
		if p, err := s.Authenticate(ctx, tok); err != nil || p.Cards != on {
			t.Fatalf("%+v %v", p, err)
		}
	}
	_ = s.RevokeAPIToken(ctx, id)
	for _, gone := range []string{id, "tok_none"} {
		if err := s.MarkCards(ctx, gone, true); !errors.Is(err, ErrBadToken) {
			t.Fatalf("%s: %v", gone, err)
		}
	}
}

func TestASessionStretchesAnHourAtATimeInItsLastMinutesUpToADay(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	tok, _ := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	sess, err := s.Setup(ctx, tok, "Me", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	end := now.Add(sessionTTL)
	if exp, can, err := s.SessionExpiry(ctx, sess); err != nil || can || !exp.Equal(end) {
		t.Fatalf("%v %v %v", exp, can, err)
	}
	if _, err := s.ExtendSession(ctx, sess); !errors.Is(err, ErrSessionNotExtendable) {
		t.Fatalf("stretched early: %v", err)
	}
	for i := range 30 {
		*now = end.Add(-time.Minute)
		exp, err := s.ExtendSession(ctx, sess)
		if i >= 24 {
			if !errors.Is(err, ErrSessionNotExtendable) {
				t.Fatalf("stretched past a day: %d %v", i, err)
			}
			break
		}
		if err != nil || !exp.Equal(end.Add(time.Hour)) {
			t.Fatalf("%d: %v %v", i, exp, err)
		}
		end = exp
	}
	if _, err := s.ExtendSession(ctx, "pc_token"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("a token stretched a session")
	}
}
