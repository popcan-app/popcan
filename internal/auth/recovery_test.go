package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fixedPolicy struct{ session, token time.Duration }

func (p fixedPolicy) SessionTTL(context.Context) time.Duration  { return p.session }
func (p fixedPolicy) TokenMaxAge(context.Context) time.Duration { return p.token }

func ownerSvc(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	s, now := newSvc(t)
	tok, _ := s.NewSetupToken(context.Background(), PurposeSetup, time.Hour)
	if _, err := s.Setup(context.Background(), tok, "Me", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	return s, now
}

func TestRecoveryCodes(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	if _, err := s.NewRecoveryCodes(ctx); !errors.Is(err, ErrNoOwner) {
		t.Fatalf("codes before an owner: %v", err)
	}
	s, _ = ownerSvc(t)
	codes, err := s.NewRecoveryCodes(ctx)
	if err != nil || len(codes) != RecoveryCodes {
		t.Fatalf("codes: %v %d", err, len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if seen[c] || len(c) != 14 {
			t.Fatalf("code %q", c)
		}
		seen[c] = true
	}
	link, err := s.RedeemRecoveryCode(ctx, " "+strings.ToUpper(strings.ReplaceAll(codes[0], "-", ""))+" ")
	if err != nil || !strings.HasPrefix(link, SetupPrefix) {
		t.Fatalf("redeem: %v", err)
	}
	if err := s.CheckSetupToken(ctx, PurposeRecover, link); err != nil {
		t.Fatalf("link: %v", err)
	}
	if n, _ := s.RecoveryCodesLeft(ctx); n != RecoveryCodes-1 {
		t.Fatalf("left %d", n)
	}
	if _, err := s.RedeemRecoveryCode(ctx, codes[0]); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("replayed code: %v", err)
	}
	fresh, _ := s.NewRecoveryCodes(ctx)
	if _, err := s.RedeemRecoveryCode(ctx, codes[1]); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("old set still works: %v", err)
	}
	if _, err := s.RedeemRecoveryCode(ctx, fresh[1]); err != nil {
		t.Fatalf("new set: %v", err)
	}
}

func TestRecoveryCodeAttacks(t *testing.T) {
	ctx := context.Background()
	s, now := ownerSvc(t)
	codes, _ := s.NewRecoveryCodes(ctx)
	for _, bad := range []string{"", "aaaa-aaaa-aaa", "aaaa-aaaa-aaaaa", "aaaa\x00aaaa-aaaa", "ааaa-aaaa-aaaa", strings.Repeat("a", 100), "iiii-oooo-0000"} {
		if _, err := s.RedeemRecoveryCode(ctx, bad); !errors.Is(err, ErrBadCredentials) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	for range maxFailures {
		_, _ = s.RedeemRecoveryCode(ctx, "aaaa-aaaa-aaaa")
	}
	if _, err := s.RedeemRecoveryCode(ctx, codes[0]); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("not limited: %v", err)
	}
	*now = now.Add(failWindow + time.Second)
	if _, err := s.RedeemRecoveryCode(ctx, codes[0]); err != nil {
		t.Fatal(err)
	}
}

func TestPolicy(t *testing.T) {
	ctx := context.Background()
	s, now := ownerSvc(t)
	s.SetPolicy(fixedPolicy{session: 24 * time.Hour, token: 7 * 24 * time.Hour})
	sess, err := s.Login(ctx, "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	_, tok, exp, err := s.CreateOwnerToken(ctx, "cli", []string{"devices.read"}, 0, "")
	if err != nil || !exp.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("capped expiry: %v %v", err, exp)
	}
	if _, _, exp, _ := s.CreateOwnerToken(ctx, "cli", []string{"devices.read"}, 90*24*time.Hour, ""); !exp.Equal(now.Add(7 * 24 * time.Hour)) {
		t.Fatalf("over max: %v", exp)
	}
	if _, _, _, err := s.CreateOwnerToken(ctx, "cli", []string{"devices.read"}, -time.Hour, ""); !errors.Is(err, ErrBadToken) {
		t.Fatalf("negative: %v", err)
	}
	*now = now.Add(25 * time.Hour)
	if _, err := s.Authenticate(ctx, sess); err == nil {
		t.Fatal("session outlived its policy")
	}
	if _, err := s.Authenticate(ctx, tok); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(7 * 24 * time.Hour)
	if _, err := s.Authenticate(ctx, tok); err == nil {
		t.Fatal("expired token works")
	}
}

func FuzzNormalizeRecoveryCode(f *testing.F) {
	f.Add("abcd-efgh-jkmn")
	f.Add("ABCD EFGH JKMN")
	f.Add("\xff\xfe")
	f.Fuzz(func(t *testing.T, s string) {
		n, ok := NormalizeRecoveryCode(s)
		if !ok {
			return
		}
		if again, ok2 := NormalizeRecoveryCode(n); !ok2 || again != n || len(n) != 14 {
			t.Fatalf("%q -> %q", s, n)
		}
	})
}

func TestTokenPrincipal(t *testing.T) {
	ctx := context.Background()
	s, now := ownerSvc(t)
	id, _, _, err := s.CreateOwnerToken(ctx, "cli", []string{"mail.read"}, time.Hour, ModeDev)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.TokenPrincipal(ctx, id)
	if err != nil || p.Kind != "token" || p.TokenID != id || !p.Can("mail.read") || p.Can("mail.write") {
		t.Fatalf("%v %+v", err, p)
	}
	*now = now.Add(2 * time.Hour)
	if _, err := s.TokenPrincipal(ctx, id); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired token: %v", err)
	}
	id, _, _, _ = s.CreateOwnerToken(ctx, "other", []string{"mail.read"}, 0, "")
	_ = s.RevokeAPIToken(ctx, id)
	for _, id := range []string{id, "", "tok_none"} {
		if p, err := s.TokenPrincipal(ctx, id); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("%q: %v %+v", id, err, p)
		}
	}
}
