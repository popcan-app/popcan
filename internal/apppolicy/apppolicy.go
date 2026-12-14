package apppolicy

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

var ErrInvalid = errors.New("apppolicy: invalid request")

type Service struct {
	q   *db.Queries
	now func() time.Time
}

func New(q *db.Queries, now func() time.Time) *Service { return &Service{q: q, now: now} }

func (s *Service) AgentsAllowed(ctx context.Context, target string) (bool, error) {
	pkg, user, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return false, ErrInvalid
	}
	v, err := s.q.AppPolicyGet(ctx, db.AppPolicyGetParams{Device: fleet.PhoneID, Package: deviceapi.FormatAppTarget(pkg, user)})
	if err == nil {
		return v == 0, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if user > 0 {
		v, err = s.q.AppPolicyGet(ctx, db.AppPolicyGetParams{Device: fleet.PhoneID, Package: pkg})
		if err == nil {
			return v == 0, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	return true, nil
}

func (s *Service) SetAgentsAllowed(ctx context.Context, target string, allowed bool) error {
	pkg, user, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return ErrInvalid
	}
	canon := deviceapi.FormatAppTarget(pkg, user)
	if allowed {
		if user == 0 {
			return s.q.AppPolicyDelete(ctx, db.AppPolicyDeleteParams{Device: fleet.PhoneID, Package: canon})
		}
		return s.q.AppPolicySet(ctx, db.AppPolicySetParams{Device: fleet.PhoneID, Package: canon, AgentsBlocked: 0, UpdatedAt: s.now().Unix()})
	}
	return s.q.AppPolicySet(ctx, db.AppPolicySetParams{Device: fleet.PhoneID, Package: canon, AgentsBlocked: 1, UpdatedAt: s.now().Unix()})
}

func (s *Service) Blocked(ctx context.Context) (map[string]bool, error) {
	rows, err := s.q.AppPolicyBlocked(ctx, fleet.PhoneID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, p := range rows {
		out[p] = true
	}
	return out, nil
}
