package appdata

import (
	"context"
	"database/sql"

	"github.com/popcan-app/popcan/internal/sqlview"
)

const BlobHead = 48

func (s *Store) with(ctx context.Context, device, pkg, path string, f func(sqlview.Querier) error) (err error) {
	_, file, err := s.locate(device, pkg, path)
	if err != nil {
		return err
	}
	if !s.acquire() {
		return ErrBusy
	}
	defer s.release()
	defer func() {
		if recover() != nil {
			err = sqlview.ErrFailed
		}
	}()
	db, err := sql.Open("sqlite", dsn(file, "mode=ro&immutable=1&_pragma=query_only(1)&_pragma=trusted_schema(0)"))
	if err != nil {
		return sqlview.ErrFailed
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	c, err := db.Conn(ctx)
	if err != nil {
		return sqlview.ErrFailed
	}
	defer c.Close()
	if err := sqlview.Configure(c, func() sqlview.Mode { return sqlview.ModeRead }); err != nil {
		return sqlview.ErrFailed
	}
	return f(func(ctx context.Context, q string, args []any) (sqlview.Result, error) {
		return sqlview.Query(ctx, c, q, args, sqlview.Options{BlobHead: BlobHead})
	})
}

func (s *Store) Tables(ctx context.Context, device, pkg, path string) ([]sqlview.Table, error) {
	var out []sqlview.Table
	err := s.with(ctx, device, pkg, path, func(q sqlview.Querier) error {
		var err error
		out, err = sqlview.Tables(ctx, q)
		return err
	})
	return out, err
}

func (s *Store) Rows(ctx context.Context, device, pkg, path, table string, limit, offset int) (sqlview.Result, error) {
	var out sqlview.Result
	err := s.with(ctx, device, pkg, path, func(q sqlview.Querier) error {
		var err error
		out, err = sqlview.Rows(ctx, q, table, limit, offset)
		return err
	})
	return out, err
}

func (s *Store) Query(ctx context.Context, device, pkg, path, sqlText string) (sqlview.Result, error) {
	if err := sqlview.CheckSQL(sqlText, nil); err != nil {
		return sqlview.Result{}, err
	}
	var out sqlview.Result
	err := s.with(ctx, device, pkg, path, func(q sqlview.Querier) error {
		var err error
		out, err = q(ctx, sqlText, nil)
		return err
	})
	return out, err
}
