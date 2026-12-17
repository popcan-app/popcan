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

func TestPageOfLongRowsIsWhole(t *testing.T) {
	c := conn(t, sqlview.ModeWrite)
	for _, q := range []string{
		"CREATE TABLE mails (id INTEGER PRIMARY KEY, body TEXT)",
		"WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x < 150) INSERT INTO mails SELECT x, replace(hex(zeroblob(30000)), '0', 'é') FROM n",
	} {
		if _, err := c.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	r, err := sqlview.Page(t.Context(), querier(c, sqlview.Options{}), sqlview.PageQuery{Table: "mails", Columns: []string{"body"}, Key: "id", Order: []sqlview.RowOrder{{Column: "id"}}, Limit: 100, Offset: 10})
	if err != nil || r.Total != 150 || len(r.Rows) != 100 || r.Truncated {
		t.Fatalf("%d of %d rows, truncated %v, %v", len(r.Rows), r.Total, r.Truncated, err)
	}
	for i, row := range r.Rows {
		if row[1] != int64(i+11) || len([]rune(row[0].(string))) != 401 {
			t.Fatalf("row %d is %v with %d characters", i, row[1], len([]rune(row[0].(string))))
		}
	}
}

func TestPageComparesNumbersFromJSON(t *testing.T) {
	c := conn(t, sqlview.ModeWrite)
	for _, q := range []string{
		"CREATE TABLE n (words TEXT, whole INTEGER, bare)",
		"INSERT INTO n VALUES ('1000000', 1000000, 1000000), ('x', 9007199254740993, 0)",
	} {
		if _, err := c.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	q := querier(c, sqlview.Options{})
	for _, col := range []string{"words", "whole", "bare"} {
		for _, op := range []string{sqlview.OpIs, sqlview.OpContains} {
			r, err := sqlview.Page(t.Context(), q, sqlview.PageQuery{Table: "n", Columns: []string{col}, Where: []sqlview.RowFilter{{Column: col, Op: op, Value: 1e6}}})
			if err != nil || r.Total != 1 {
				t.Errorf("%s %s: %d %v", col, op, r.Total, err)
			}
		}
	}
	big := sqlview.PageQuery{Table: "n", Columns: []string{"words"}, Key: "whole", Where: []sqlview.RowFilter{{Column: "words", Op: sqlview.OpIs, Value: "x"}}}
	r, err := sqlview.Page(t.Context(), q, big)
	if err != nil || r.Rows[0][1] != "9007199254740993" {
		t.Fatalf("%v %v", r.Rows, err)
	}
	big.Where = []sqlview.RowFilter{{Column: "whole", Op: sqlview.OpIs, Value: r.Rows[0][1]}}
	if r, err = sqlview.Page(t.Context(), q, big); err != nil || r.Total != 1 {
		t.Fatalf("a long key does not find its row: %d %v", r.Total, err)
	}
}
