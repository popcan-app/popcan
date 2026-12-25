package auth

import (
	"errors"
	"testing"
	"time"
)

func TestALinkSaysWhyItIsDeadOnlyToWhoHasIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, now := newSvc(t)
	old, err := s.NewSetupToken(ctx, PurposeSetup, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(2 * time.Minute)
	if err := s.CheckSetupToken(ctx, PurposeSetup, old); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expired: %v", err)
	}
	if err := s.CheckSetupToken(ctx, PurposeRecover, old); !errors.Is(err, ErrBadToken) || errors.Is(err, ErrLinkExpired) {
		t.Fatalf("for something else: %v", err)
	}
	tok, _ := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	if err := s.CheckSetupToken(ctx, PurposeSetup, "pcu_guess"); !errors.Is(err, ErrBadToken) || errors.Is(err, ErrLinkExpired) || errors.Is(err, ErrLinkUsed) {
		t.Fatalf("a guess: %v", err)
	}
	if _, err := s.Setup(ctx, tok, "Me", good, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSetupToken(ctx, PurposeSetup, tok); !errors.Is(err, ErrLinkUsed) {
		t.Fatalf("used: %v", err)
	}
	rec, _ := s.NewSetupToken(ctx, PurposeRecover, time.Hour)
	if _, err := s.Recover(ctx, rec, good, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Recover(ctx, rec, good, ""); !errors.Is(err, ErrLinkUsed) {
		t.Fatalf("used twice: %v", err)
	}
	*now = now.Add(linkMemory + 2*time.Hour)
	if _, err := s.NewSetupToken(ctx, PurposeRecover, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSetupToken(ctx, PurposeRecover, rec); !errors.Is(err, ErrBadToken) || errors.Is(err, ErrLinkUsed) {
		t.Fatalf("remembered for ever: %v", err)
	}
}

func TestTooManyTriesSayWhenToComeBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, now := ownerSvc(t)
	for range maxFailures {
		_, _ = s.Login(ctx, stranger, wrong, "")
		*now = now.Add(time.Second)
	}
	_, err := s.Login(ctx, stranger, good, "")
	limited, ok := errors.AsType[*Limited](err)
	if !ok || !errors.Is(err, ErrRateLimited) || limited.After != failWindow-maxFailures*time.Second {
		t.Fatalf("%v %+v", err, limited)
	}
	*now = now.Add(limited.After)
	if _, err := s.Login(ctx, stranger, good, ""); err != nil {
		t.Fatalf("still limited after the time it named: %v", err)
	}
}

func TestARefusedPasskeyAndCodeAreNoWrongPassword(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _ := ownerSvc(t)
	if _, err := s.RedeemRecoveryCode(ctx, "aaaa-aaaa-aaaa"); !errors.Is(err, ErrBadCode) || !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("code: %v", err)
	}
	if _, err := s.FinishPasskeyLogin(ctx, panel, "gone", nil, ""); !errors.Is(err, ErrCeremony) {
		t.Fatalf("late: %v", err)
	}
	addPasskey(t, s)
	_, id, err := s.BeginPasskeyLogin(ctx, panel, stranger)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishPasskeyLogin(ctx, panel, id, []byte(`{}`), ""); !errors.Is(err, ErrPasskeyRefused) || !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("passkey: %v", err)
	}
}
