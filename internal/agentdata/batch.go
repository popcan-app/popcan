package agentdata

import (
	"context"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/sqlview"
)

const (
	MaxBatch     = 1000
	BatchTimeout = 20 * time.Second
)

type Stmt struct {
	SQL    string `json:"sql"`
	Params []any  `json:"params,omitempty"`
}

// Batch runs statements in one transaction: all of them apply or none does.
func (s *Store) Batch(ctx context.Context, o Owner, file string, stmts []Stmt, mode Mode) ([]ExecResult, error) {
	if len(stmts) == 0 {
		return []ExecResult{}, nil
	}
	if len(stmts) > MaxBatch {
		return nil, fmt.Errorf("%w: %d statements in one batch, at most %d; split the rows", ErrInvalid, len(stmts), MaxBatch)
	}
	for i, st := range stmts {
		if err := sqlview.CheckSQL(st.SQL, st.Params); err != nil {
			return nil, fmt.Errorf("statement %d: %w", i+1, err)
		}
	}
	mode, err := s.allowed(ctx, o, mode)
	if err != nil {
		return nil, err
	}
	if mode != ModeRead {
		if used, _ := s.Size(o); used > MaxOwnerBytes {
			return nil, fmt.Errorf("%w: storage", ErrTooLarge)
		}
	}
	c, err := s.conn(ctx, o, file, mode != ModeRead)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, BatchTimeout)
	defer cancel()
	control := func(ctx context.Context, q string) error {
		c.mode.Store(int32(modeCopy))
		defer c.mode.Store(int32(mode))
		_, err := c.c.ExecContext(ctx, q)
		return err
	}
	if err := control(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, sqlview.MapErr(err)
	}
	out := make([]ExecResult, 0, len(stmts))
	for i, st := range stmts {
		r, err := c.c.ExecContext(ctx, st.SQL, sqlview.NormArgs(st.Params)...)
		if err != nil {
			_ = control(context.WithoutCancel(ctx), "ROLLBACK")
			return nil, fmt.Errorf("statement %d: %w", i+1, sqlview.MapErr(err))
		}
		ra, _ := r.RowsAffected()
		id, _ := r.LastInsertId()
		out = append(out, ExecResult{RowsAffected: ra, LastInsertID: id})
	}
	if err := control(ctx, "COMMIT"); err != nil {
		_ = control(context.WithoutCancel(ctx), "ROLLBACK")
		return nil, sqlview.MapErr(err)
	}
	return out, nil
}
