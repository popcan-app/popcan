package auth

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	RecoveryCodes   = 10
	recoveryAlpha   = "abcdefghjkmnpqrstuvwxyz23456789"
	recoveryGroups  = 3
	recoveryGroup   = 4
	// RecoveryLinkTTL is how long a redeemed recovery code lets its owner set a new password.
	RecoveryLinkTTL = 15 * time.Minute
)

func newRecoveryCode() (string, error) {
	b := make([]byte, recoveryGroups*recoveryGroup)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var out strings.Builder
	for i, c := range b {
		if i > 0 && i%recoveryGroup == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(recoveryAlpha[int(c)%len(recoveryAlpha)])
	}
	return out.String(), nil
}

func NormalizeRecoveryCode(code string) (string, bool) {
	if len(code) > 64 {
		return "", false
	}
	var raw []byte
	for _, r := range strings.ToLower(code) {
		switch {
		case r == '-' || r == ' ':
		case r < 128 && strings.ContainsRune(recoveryAlpha, r):
			if len(raw) == recoveryGroups*recoveryGroup {
				return "", false
			}
			raw = append(raw, byte(r))
		default:
			return "", false
		}
	}
	if len(raw) != recoveryGroups*recoveryGroup {
		return "", false
	}
	var out strings.Builder
	for i, c := range raw {
		if i > 0 && i%recoveryGroup == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(c)
	}
	return out.String(), true
}

func (s *Service) NewRecoveryCodes(ctx context.Context) ([]string, error) {
	if _, err := s.q.GetOwner(ctx); err != nil {
		return nil, ErrNoOwner
	}
	codes := make([]string, RecoveryCodes)
	for i := range codes {
		c, err := newRecoveryCode()
		if err != nil {
			return nil, err
		}
		codes[i] = c
	}
	if err := s.q.DeleteRecoveryCodes(ctx); err != nil {
		return nil, err
	}
	at := s.now().Unix()
	for _, c := range codes {
		if err := s.q.AddRecoveryCode(ctx, db.AddRecoveryCodeParams{CodeHash: HashToken(c), CreatedAt: at}); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

func (s *Service) RecoveryCodesLeft(ctx context.Context) (int, error) {
	n, err := s.q.CountRecoveryCodes(ctx)
	return int(n), err
}

// RedeemRecoveryCode counts no attempts: a code has 59 random bits and costs one lookup, and a limit would let a
// stranger lock the owner out.
func (s *Service) RedeemRecoveryCode(ctx context.Context, code string) (string, error) {
	norm, ok := NormalizeRecoveryCode(code)
	if !ok {
		return "", ErrBadCode
	}
	if _, err := s.q.TakeRecoveryCode(ctx, HashToken(norm)); err != nil {
		return "", ErrBadCode
	}
	return s.NewSetupToken(ctx, PurposeRecover, RecoveryLinkTTL)
}
