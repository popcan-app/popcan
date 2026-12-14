package sqlview

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type Column struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	PK      bool   `json:"pk"`
	NotNull bool   `json:"notNull"`
}

type Index struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

type Table struct {
	Name    string   `json:"name"`
	Rows    int64    `json:"rows"`
	Columns []Column `json:"columns"`
	Indexes []Index  `json:"indexes"`
}

type Querier func(ctx context.Context, q string, args []any) (Result, error)

func Quote(id string) string { return `"` + strings.ReplaceAll(id, `"`, `""`) + `"` }

func AsInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	}
	return 0
}

func AsString(v any) string {
	s, _ := v.(string)
	return s
}

func TableNames(ctx context.Context, q Querier) ([]string, error) {
	r, err := q(ctx, fmt.Sprintf("SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%%' ORDER BY name LIMIT %d", MaxTables), nil)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		if n, ok := row[0].(string); ok {
			out = append(out, n)
		}
	}
	return out, nil
}

func Tables(ctx context.Context, q Querier) ([]Table, error) {
	names, err := TableNames(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]Table, 0, len(names))
	for _, n := range names {
		t := Table{Name: n, Columns: []Column{}, Indexes: []Index{}}
		cols, err := q(ctx, "SELECT name, type, pk, \"notnull\" FROM pragma_table_info(?)", []any{n})
		if err != nil {
			return nil, err
		}
		for _, c := range cols.Rows {
			t.Columns = append(t.Columns, Column{Name: AsString(c[0]), Type: AsString(c[1]), PK: AsInt(c[2]) > 0, NotNull: AsInt(c[3]) > 0})
		}
		idx, err := q(ctx, "SELECT name, \"unique\" FROM pragma_index_list(?) ORDER BY name", []any{n})
		if err != nil {
			return nil, err
		}
		for _, i := range idx.Rows {
			ix := Index{Name: AsString(i[0]), Unique: AsInt(i[1]) > 0, Columns: []string{}}
			ic, err := q(ctx, "SELECT name FROM pragma_index_info(?) ORDER BY seqno", []any{ix.Name})
			if err != nil {
				return nil, err
			}
			for _, c := range ic.Rows {
				ix.Columns = append(ix.Columns, AsString(c[0]))
			}
			t.Indexes = append(t.Indexes, ix)
		}
		cnt, err := q(ctx, "SELECT count(*) FROM "+Quote(n), nil)
		if err != nil {
			return nil, err
		}
		if len(cnt.Rows) == 1 {
			t.Rows = AsInt(cnt.Rows[0][0])
		}
		out = append(out, t)
	}
	return out, nil
}

func Rows(ctx context.Context, q Querier, table string, limit, offset int) (Result, error) {
	names, err := TableNames(ctx, q)
	if err != nil {
		return Result{}, err
	}
	found := false
	for _, n := range names {
		found = found || n == table
	}
	if !found {
		return Result{}, ErrNotFound
	}
	if limit <= 0 || limit > MaxRows {
		limit = 100
	}
	return q(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT %d OFFSET %d", Quote(table), limit, max(0, offset)), nil)
}
