package sqlview

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxPage       = 200
	maxPageNames  = 30
	maxSearchText = 200
	maxPageText   = 400
	MaxSafeInt    = 1<<53 - 1
)

// Operators of a RowFilter. Their order is the one a panel offers them in.
const (
	OpContains = "contains"
	OpIs       = "is"
	OpFrom     = "from"
	OpTo       = "to"
	OpEmpty    = "empty"
)

// RowFilter is one condition on a column; its value is always bound, never part of the statement.
type RowFilter struct {
	Column string `json:"column" maxLength:"63"`
	Op     string `json:"op" enum:"contains,is,from,to,empty"`
	Value  any    `json:"value,omitempty" doc:"A string, a number or a boolean; nothing for empty"`
}

type RowOrder struct {
	Column string `json:"column" maxLength:"63"`
	Desc   bool   `json:"desc,omitempty"`
}

// PageQuery asks for a page of one table by names alone, so whoever fills it never writes SQL.
type PageQuery struct {
	Table   string
	Columns []string
	// Key is read whole as one more column at the end. The others are cut to maxPageText characters.
	Key   string
	Where []RowFilter
	// Search is looked for in every column of SearchIn.
	Search   string
	SearchIn []string
	Order    []RowOrder
	Limit    int
	Offset   int
	// Whole leaves long texts as they are, for one who masks them before cutting.
	Whole bool
}

type PageResult struct {
	Result
	Total int64 `json:"total" doc:"How many rows match"`
}

// Page reads a page of a table. Every name is looked up in the schema of the file first.
func Page(ctx context.Context, q Querier, p PageQuery) (PageResult, error) {
	have, err := columnsOf(ctx, q, p.Table)
	if err != nil {
		return PageResult{}, err
	}
	names := slices.Concat(p.Columns, p.SearchIn)
	if p.Key != "" {
		names = append(names, p.Key)
	}
	for _, m := range p.Where {
		names = append(names, m.Column)
	}
	for _, o := range p.Order {
		names = append(names, o.Column)
	}
	if len(p.Columns) == 0 || len(p.Columns) > maxPageNames || len(p.SearchIn) > maxPageNames || len(p.Where) > maxPageNames || len(p.Order) > maxPageNames {
		return PageResult{}, fmt.Errorf("%w: a page takes 1 to %d columns and as many conditions", ErrInvalid, maxPageNames)
	}
	for _, n := range names {
		if !slices.Contains(have, n) {
			return PageResult{}, fmt.Errorf("%w: table %s has no column %s", ErrInvalid, label(p.Table), label(n))
		}
	}
	where, args, err := conditions(p)
	if err != nil {
		return PageResult{}, err
	}
	from := " FROM " + Quote(p.Table) + where
	var out PageResult
	count, err := q(ctx, "SELECT count(*)"+from, args)
	if err != nil {
		return PageResult{}, err
	}
	if len(count.Rows) == 1 {
		out.Total = AsInt(count.Rows[0][0])
	}
	limit := p.Limit
	if limit <= 0 || limit > MaxPage {
		limit = MaxPage
	}
	cells := p.Columns
	if p.Key != "" {
		cells = append(slices.Clone(cells), p.Key)
	}
	// One result holds only so many bytes, so a page of long rows takes more than one.
	for at := 0; ; at = len(out.Rows) {
		r, err := q(ctx, "SELECT "+quoted(cells)+from+ordering(p.Order)+fmt.Sprintf(" LIMIT %d OFFSET %d", limit-at, max(0, p.Offset)+at), args)
		if err != nil {
			return PageResult{}, err
		}
		for _, row := range r.Rows {
			for i := range row {
				if row[i] = exact(row[i]); i < len(p.Columns) && !p.Whole {
					row[i] = shorten(row[i])
				}
			}
		}
		out.Columns, out.Rows = r.Columns, append(out.Rows, r.Rows...)
		if !r.Truncated || len(r.Rows) == 0 {
			return out, nil
		}
	}
}

func columnsOf(ctx context.Context, q Querier, table string) ([]string, error) {
	r, err := q(ctx, "SELECT i.name FROM sqlite_schema AS s, pragma_table_xinfo(s.name) AS i WHERE s.type IN ('table', 'view') AND s.name = ? AND s.name NOT LIKE 'sqlite_%'", []any{table})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		out = append(out, AsString(row[0]))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no table %s", ErrNotFound, label(table))
	}
	return out, nil
}

func conditions(p PageQuery) (string, []any, error) {
	var parts []string
	var args []any
	for _, m := range p.Where {
		col := Quote(m.Column)
		m.Value = bound(m.Value)
		if m.Op != OpEmpty {
			switch m.Value.(type) {
			case string, bool, int, int64, float64:
			default:
				return "", nil, fmt.Errorf("%w: the value for %s is a %s; use a string, a number or a boolean", ErrInvalid, label(m.Column), argKind(m.Value))
			}
		}
		switch m.Op {
		case OpIs:
			parts, args = append(parts, col+" = ?"), append(args, m.Value)
		case OpFrom:
			parts, args = append(parts, col+" >= ?"), append(args, m.Value)
		case OpTo:
			parts, args = append(parts, col+" <= ?"), append(args, m.Value)
		case OpEmpty:
			parts = append(parts, "("+col+" IS NULL OR "+col+" = '')")
		case OpContains:
			parts, args = append(parts, col+` LIKE ? ESCAPE '\'`), append(args, like(plain(m.Value)))
		default:
			return "", nil, fmt.Errorf("%w: no condition %s", ErrInvalid, label(m.Op))
		}
	}
	if p.Search != "" {
		if len(p.SearchIn) == 0 || utf8.RuneCountInString(p.Search) > maxSearchText {
			return "", nil, fmt.Errorf("%w: this table cannot be searched for that", ErrInvalid)
		}
		any := make([]string, len(p.SearchIn))
		for i, c := range p.SearchIn {
			any[i] = Quote(c) + ` LIKE ? ESCAPE '\'`
			args = append(args, like(p.Search))
		}
		parts = append(parts, "("+strings.Join(any, " OR ")+")")
	}
	if len(parts) == 0 {
		return "", nil, nil
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}

func plain(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func like(v string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(v) + "%"
}

func ordering(by []RowOrder) string {
	if len(by) == 0 {
		return ""
	}
	out := make([]string, len(by))
	for i, o := range by {
		if out[i] = Quote(o.Column); o.Desc {
			out[i] += " DESC"
		}
	}
	return " ORDER BY " + strings.Join(out, ", ")
}

func quoted(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = Quote(n)
	}
	return strings.Join(out, ", ")
}

// shorten keeps the start of a long text: a page shows cells, not documents.
func shorten(v any) any {
	s, ok := v.(string)
	if !ok || len(s) <= maxPageText {
		return v
	}
	n := 0
	for i := range s {
		if n == maxPageText {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

// bound is a value from JSON as a column compares it: 5 there is a float, which a text column would hold as 5.0.
func bound(v any) any {
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) <= MaxSafeInt {
		return int64(f)
	}
	return v
}

// exact keeps the digits of a whole number JSON readers would round, as text.
func exact(v any) any {
	if n, ok := v.(int64); ok && (n > MaxSafeInt || n < -MaxSafeInt) {
		return strconv.FormatInt(n, 10)
	}
	return v
}

func label(v string) string {
	r := []rune(strings.ToValidUTF8(v, "?"))
	return fmt.Sprintf("%q", string(r[:min(len(r), 64)]))
}
