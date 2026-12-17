package sqlview_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/sqlview"
)

func orders(t testing.TB) sqlview.Querier {
	c := conn(t, sqlview.ModeWrite)
	for _, q := range []string{
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, shop TEXT, sum REAL, "odd ""name" TEXT)`,
		`INSERT INTO orders VALUES (1, 'Corner', 4.5, 'a'), (2, '100% Coffee', 2, ''), (3, 'corner_2', 9, NULL), (4, 'Bakery', 7, 'b')`,
		`CREATE VIEW cheap AS SELECT id, shop FROM orders WHERE sum < 5`,
	} {
		if _, err := c.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	return querier(c, sqlview.Options{})
}

func TestPage(t *testing.T) {
	q := orders(t)
	for _, c := range []struct {
		name  string
		p     sqlview.PageQuery
		ids   string
		total int64
	}{
		{"all, newest first", sqlview.PageQuery{Order: []sqlview.RowOrder{{Column: "id", Desc: true}}}, "4 3 2 1", 4},
		{"second page", sqlview.PageQuery{Order: []sqlview.RowOrder{{Column: "id"}}, Limit: 2, Offset: 2}, "3 4", 4},
		{"search is not case sensitive", sqlview.PageQuery{Search: "CORNER", SearchIn: []string{"shop"}}, "1 3", 2},
		{"a percent sign is a percent sign", sqlview.PageQuery{Search: "0%", SearchIn: []string{"shop"}}, "2", 1},
		{"an underscore is an underscore", sqlview.PageQuery{Where: []sqlview.RowFilter{{Column: "shop", Op: sqlview.OpContains, Value: "r_"}}}, "3", 1},
		{"from and to", sqlview.PageQuery{Where: []sqlview.RowFilter{{Column: "sum", Op: sqlview.OpFrom, Value: 4.5}, {Column: "sum", Op: sqlview.OpTo, Value: 7.0}}}, "1 4", 2},
		{"is", sqlview.PageQuery{Where: []sqlview.RowFilter{{Column: "shop", Op: sqlview.OpIs, Value: "' OR 1=1 --"}}}, "", 0},
		{"empty, under an odd name", sqlview.PageQuery{Where: []sqlview.RowFilter{{Column: `odd "name`, Op: sqlview.OpEmpty}}}, "2 3", 2},
		{"a view", sqlview.PageQuery{Table: "cheap"}, "1 2", 2},
	} {
		if c.p.Table == "" {
			c.p.Table = "orders"
		}
		c.p.Columns = []string{"id", "shop"}
		r, err := sqlview.Page(t.Context(), q, c.p)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var ids []string
		for _, row := range r.Rows {
			ids = append(ids, string(rune('0'+sqlview.AsInt(row[0]))))
		}
		if got := strings.Join(ids, " "); got != c.ids || r.Total != c.total {
			t.Errorf("%s: %q of %d, want %q of %d", c.name, got, r.Total, c.ids, c.total)
		}
	}
}

func TestPageRefusesNamesThatAreNotThere(t *testing.T) {
	q := orders(t)
	cols := []string{"id"}
	for name, p := range map[string]sqlview.PageQuery{
		"table":         {Table: "orders; DROP TABLE orders", Columns: cols},
		"schema":        {Table: "sqlite_schema", Columns: []string{"sql"}},
		"column":        {Table: "orders", Columns: []string{"1; DROP TABLE orders"}},
		"no columns":    {Table: "orders"},
		"order":         {Table: "orders", Columns: cols, Order: []sqlview.RowOrder{{Column: "random()"}}},
		"where":         {Table: "orders", Columns: cols, Where: []sqlview.RowFilter{{Column: "x", Op: "is", Value: 1.0}}},
		"operator":      {Table: "orders", Columns: cols, Where: []sqlview.RowFilter{{Column: "id", Op: "= 1 OR", Value: 1.0}}},
		"value":         {Table: "orders", Columns: cols, Where: []sqlview.RowFilter{{Column: "id", Op: "is", Value: []any{1.0}}}},
		"search in":     {Table: "orders", Columns: cols, Search: "x", SearchIn: []string{"x"}},
		"not searched":  {Table: "orders", Columns: cols, Search: "x"},
		"a long search": {Table: "orders", Columns: cols, Search: strings.Repeat("x", 201), SearchIn: []string{"shop"}},
	} {
		if _, err := sqlview.Page(t.Context(), q, p); !errors.Is(err, sqlview.ErrInvalid) && !errors.Is(err, sqlview.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzPage(f *testing.F) {
	f.Add("orders", "shop", "contains", "x", "y")
	f.Add("cheap", `odd "name`, "is", `" OR 1=1`, `%_\`)
	q := orders(f)
	f.Fuzz(func(t *testing.T, table, col, op, value, search string) {
		p := sqlview.PageQuery{Table: table, Columns: []string{col}, Where: []sqlview.RowFilter{{Column: col, Op: op, Value: value}}, Search: search, SearchIn: []string{col}, Order: []sqlview.RowOrder{{Column: col}}}
		r, err := sqlview.Page(t.Context(), q, p)
		if err == nil && (r.Total > 4 || len(r.Rows) > 4) {
			t.Fatalf("%d rows", r.Total)
		}
		if err != nil && !errors.Is(err, sqlview.ErrInvalid) && !errors.Is(err, sqlview.ErrNotFound) && !errors.Is(err, sqlview.ErrTooLarge) {
			t.Fatalf("%q: %v", []string{table, col, op, value, search}, err)
		}
	})
}
