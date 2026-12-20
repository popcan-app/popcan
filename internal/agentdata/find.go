package agentdata

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/sqlview"
)

// FindTimeout bounds how long Find reads one file.
const FindTimeout = CheckTimeout

// Find calls each with every value in the owner's databases that holds needle, in every column of every table.
func (s *Store) Find(ctx context.Context, o Owner, needle string, each func(string)) error {
	if !o.Valid() || needle == "" {
		return ErrInvalid
	}
	files, err := s.files(o)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := s.find(ctx, o, f.Name, needle, each); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) find(ctx context.Context, o Owner, file, needle string, each func(string)) error {
	c, err := s.conn(ctx, o, file, false)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.release(c)
	ctx, cancel := context.WithTimeout(ctx, FindTimeout)
	defer cancel()
	return c.withReader(ctx, func(r *reader) error {
		r.mode.Store(int32(modeCopy))
		defer r.mode.Store(int32(ModeRead))
		cols, err := columns(ctx, r.c)
		if err != nil {
			return sqlview.MapErr(err)
		}
		for _, tc := range cols {
			q := "SELECT CAST(" + quote(tc[1]) + " AS TEXT) FROM " + quote(tc[0]) + " WHERE instr(CAST(" + quote(tc[1]) + " AS TEXT), ?) > 0"
			if err := scan(ctx, r.c, q, needle, each); err != nil {
				return sqlview.MapErr(err)
			}
		}
		return nil
	})
}

func columns(ctx context.Context, c *sql.Conn) ([][2]string, error) {
	rows, err := c.QueryContext(ctx, "SELECT m.name, p.name FROM sqlite_schema m JOIN pragma_table_info(m.name) p WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' ORDER BY m.name, p.cid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var tc [2]string
		if err := rows.Scan(&tc[0], &tc[1]); err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

func scan(ctx context.Context, c *sql.Conn, q, needle string, each func(string)) error {
	rows, err := c.QueryContext(ctx, q, needle)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			return err
		}
		each(v.String)
	}
	return rows.Err()
}

func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
