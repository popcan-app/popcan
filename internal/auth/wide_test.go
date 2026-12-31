package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestOneConnectionCannotUseUpTheSharedLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _ := ownerSvc(t)
	hashes := countHashes(s)
	for i := range 2 * maxAttempts {
		_, _ = s.Login(ctx, fmt.Sprintf("2001:db8:1:5%02x::/64", i%256), wrong, "")
	}
	if n := hashes.Load(); n != maxWideFailures {
		t.Fatalf("%d passwords tried from one /56", n)
	}
	for _, other := range []string{home, "2001:db8:1:600::/64"} {
		if _, err := s.Login(ctx, other, good, ""); err != nil {
			t.Fatalf("%s is locked out: %v", other, err)
		}
	}
}

func TestWrongCurrentPasswordsAreCounted(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, now := ownerSvc(t)
	for range maxFailures {
		if err := s.ChangePassword(ctx, stranger, "", wrong, "another long password"); !errors.Is(err, ErrBadCredentials) {
			t.Fatal(err)
		}
	}
	hashes := countHashes(s)
	if err := s.ChangePassword(ctx, stranger, "", good, "another long password"); !errors.Is(err, ErrRateLimited) || hashes.Load() != 0 {
		t.Fatalf("not limited: %v after %d hashes", err, hashes.Load())
	}
	if _, err := s.Login(ctx, stranger, good, ""); err != nil {
		t.Fatalf("the sign-in is closed too: %v", err)
	}
	if err := s.ChangePassword(ctx, home, "", good, "another long password"); err != nil {
		t.Fatalf("the owner cannot change it elsewhere: %v", err)
	}
	*now = now.Add(failWindow + time.Second)
	if err := s.ChangePassword(ctx, stranger, "", "another long password", good); err != nil {
		t.Fatal(err)
	}
}

func TestStrangersAtTheSignInDoNotStopAPasswordChange(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _ := ownerSvc(t)
	for i := range maxAttempts {
		_, _ = s.Login(ctx, fmt.Sprintf("visitor-%d", i), wrong, "")
	}
	if err := s.ChangePassword(ctx, home, "", good, "another long password"); err != nil {
		t.Fatal(err)
	}
}
