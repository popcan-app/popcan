package agentdata

import (
	"context"
	"database/sql"
	"errors"

	"github.com/popcan-app/popcan/internal/store/db"
)

type Policy struct {
	OwnerWrites bool  `json:"ownerWrites"`
	OwnerSchema bool  `json:"ownerSchema"`
	OthersRead  bool  `json:"othersRead"`
	UpdatedAt   int64 `json:"updatedAt,omitempty"`
}

var DefaultPolicy = Policy{OwnerWrites: true, OwnerSchema: true}

func (s *Store) WithPolicies(q *db.Queries) *Store {
	s.policies = q
	return s
}

func (s *Store) Policy(ctx context.Context, o Owner) (Policy, error) {
	if !o.Valid() {
		return Policy{}, ErrInvalid
	}
	if s.policies == nil {
		return DefaultPolicy, nil
	}
	r, err := s.policies.GetAgentDataPolicy(ctx, o.String())
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPolicy, nil
	}
	if err != nil {
		return Policy{}, ErrFailed
	}
	return Policy{OwnerWrites: r.OwnerWrites != 0, OwnerSchema: r.OwnerSchema != 0, OthersRead: r.OthersRead != 0, UpdatedAt: r.UpdatedAt}, nil
}

func (s *Store) SetPolicy(ctx context.Context, o Owner, p Policy) (Policy, error) {
	if !o.Valid() || s.policies == nil {
		return Policy{}, ErrInvalid
	}
	err := s.policies.PutAgentDataPolicy(ctx, db.PutAgentDataPolicyParams{Owner: o.String(), OwnerWrites: b2i(p.OwnerWrites), OwnerSchema: b2i(p.OwnerSchema), OthersRead: b2i(p.OthersRead), UpdatedAt: s.now().Unix()})
	if err != nil {
		return Policy{}, ErrFailed
	}
	return s.Policy(ctx, o)
}

func capMode(p Policy, m Mode) Mode {
	switch {
	case !p.OwnerWrites:
		return ModeRead
	case !p.OwnerSchema && m == ModeWrite:
		return ModeData
	}
	return m
}

func (s *Store) allowed(ctx context.Context, o Owner, m Mode) (Mode, error) {
	if m == ModeRead {
		return m, nil
	}
	p, err := s.Policy(ctx, o)
	if err != nil {
		return ModeRead, err
	}
	return capMode(p, m), nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
