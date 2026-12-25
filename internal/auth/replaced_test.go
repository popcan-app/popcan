package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

const next = "another long password"

func TestAPasswordReplacedWhileItIsCheckedOpensNothing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for name, try := range map[string]func(*Service) error{
		"sign-in": func(s *Service) error { _, err := s.Login(ctx, stranger, good, ""); return err },
		"change":  func(s *Service) error { return s.ChangePassword(ctx, home, "", good, "a stranger's password") },
	} {
		s, _ := ownerSvc(t)
		link, err := s.NewSetupToken(ctx, PurposeRecover, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		check := s.check
		s.check = func(enc, pw string) bool {
			ok := check(enc, pw)
			if _, err := s.Recover(ctx, link, next, ""); err != nil {
				t.Error(err)
			}
			return ok
		}
		if err := try(s); !errors.Is(err, ErrBadCredentials) {
			t.Errorf("%s with the old password: %v", name, err)
		}
		s.check = check
		if _, err := s.Login(ctx, home, next, ""); err != nil {
			t.Errorf("%s undid the recovery: %v", name, err)
		}
	}
}

func TestALinkIsUsedWhollyWhenItsVisitorLeaves(t *testing.T) {
	t.Parallel()
	fresh, _ := newSvc(t)
	owned, _ := ownerSvc(t)
	old, err := owned.Login(t.Context(), stranger, good, "")
	if err != nil {
		t.Fatal(err)
	}
	for purpose, s := range map[string]*Service{PurposeSetup: fresh, PurposeRecover: owned} {
		link, err := s.NewSetupToken(t.Context(), purpose, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		hash := s.hash
		s.hash = func(pw string) (string, error) { defer cancel(); return hash(pw) }
		if purpose == PurposeSetup {
			_, err = s.Setup(ctx, link, "Me", next, "")
		} else {
			_, err = s.Recover(ctx, link, next, "")
		}
		if err != nil {
			t.Errorf("%s: %v", purpose, err)
		}
		if _, err := s.Login(t.Context(), home, next, ""); err != nil {
			t.Errorf("%s: %v", purpose, err)
		}
	}
	if _, err := owned.Authenticate(t.Context(), old); err == nil {
		t.Error("an old session outlived the recovery")
	}
}
