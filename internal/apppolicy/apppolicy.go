package apppolicy

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

var ErrInvalid = errors.New("apppolicy: invalid request")

type Service struct {
	q   *db.Queries
	now func() time.Time
}

func New(q *db.Queries, now func() time.Time) *Service { return &Service{q: q, now: now} }

func valid(device, pkg string) bool {
	return device != "" && len(device) <= 32 && deviceapi.ValidPackage(pkg)
}

func (s *Service) AgentsAllowed(ctx context.Context, device, pkg string) (bool, error) {
	if !valid(device, pkg) {
		return false, ErrInvalid
	}
	n, err := s.q.AppPolicyIsBlocked(ctx, db.AppPolicyIsBlockedParams{Device: device, Package: pkg})
	if err != nil {
		return false, err
	}
	return n == 0, nil
}

func (s *Service) SetAgentsAllowed(ctx context.Context, device, pkg string, allowed bool) error {
	if !valid(device, pkg) {
		return ErrInvalid
	}
	if allowed {
		return s.q.AppPolicyDelete(ctx, db.AppPolicyDeleteParams{Device: device, Package: pkg})
	}
	return s.q.AppPolicySet(ctx, db.AppPolicySetParams{Device: device, Package: pkg, AgentsBlocked: 1, UpdatedAt: s.now().Unix()})
}

func (s *Service) Blocked(ctx context.Context, device string) (map[string]bool, error) {
	rows, err := s.q.AppPolicyBlocked(ctx, device)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, p := range rows {
		out[p] = true
	}
	return out, nil
}
