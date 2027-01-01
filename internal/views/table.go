package views

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxColumns  = 12
	maxLabel    = 60
	maxWhere    = 8
	maxText     = 500
	defaultFile = "main"
)

var (
	columnRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	kinds      = []string{"text", "number", "date", "time", "bool"}
)

// TableColumn is one column of a table as the panel shows it.
type TableColumn struct {
	Name  string `json:"name" maxLength:"63"`
	Label string `json:"label" maxLength:"60"`
	Kind  string `json:"kind" enum:"text,number,date,time,bool" doc:"date and time are seconds since 1970, or text that is shown as it is"`
}

// UnmarshalJSON also takes the bare name of a column.
func (c *TableColumn) UnmarshalJSON(b []byte) error {
	var name string
	if json.Unmarshal(b, &name) == nil {
		*c = TableColumn{Name: name}
		return nil
	}
	type plain TableColumn
	return strict(b, (*plain)(c))
}

// Sort is a column name, with a minus before it for the other way round.
type Sort []agentdata.RowOrder

func (s *Sort) UnmarshalJSON(b []byte) error {
	var list []string
	var one string
	if json.Unmarshal(b, &one) == nil {
		list = []string{one}
	} else if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("%w: order is a column name or a list of them, with - before it for the other way round", ErrInvalid)
	}
	*s = nil
	for _, n := range list {
		name, desc := strings.CutPrefix(n, "-")
		*s = append(*s, agentdata.RowOrder{Column: name, Desc: desc})
	}
	return nil
}

// TableLine names the columns that make a row of a table one line on the page of a Wallet item: a purchase.
type TableLine struct {
	Title    string `json:"title" maxLength:"63"`
	Amount   string `json:"amount" maxLength:"63"`
	Date     string `json:"date,omitempty" maxLength:"63"`
	Note     string `json:"note,omitempty" maxLength:"63"`
	Saved    string `json:"saved,omitempty" maxLength:"63"`
	Currency string `json:"currency,omitempty" maxLength:"3" doc:"Not a column: the currency of amount and saved when they are numbers, such as EUR"`
}

// Child is the table opened from a row: its rows whose parent column holds the key of that row.
type Child struct {
	Title   string        `json:"title,omitempty"`
	Table   string        `json:"table"`
	Parent  string        `json:"parent"`
	Columns []TableColumn `json:"columns"`
	Order   Sort          `json:"order,omitempty"`
	Search  []string      `json:"search,omitempty"`
	Filter  []string      `json:"filter,omitempty"`
	Row     *TableLine    `json:"row,omitempty"`
}

// Table names a table instead of carrying its rows: the server pages, filters and searches it itself.
type Table struct {
	Title   string         `json:"title,omitempty"`
	Skill   string         `json:"skill,omitempty"`
	File    string         `json:"file,omitempty"`
	Table   string         `json:"table"`
	Key     string         `json:"key,omitempty"`
	Columns []TableColumn  `json:"columns"`
	Order   Sort           `json:"order,omitempty"`
	Search  []string       `json:"search,omitempty"`
	Filter  []string       `json:"filter,omitempty"`
	Where   map[string]any `json:"where,omitempty"`
	Child   *Child         `json:"child,omitempty"`
	Row     *TableLine     `json:"row,omitempty"`
}

func (s Sort) MarshalJSON() ([]byte, error) {
	out := make([]string, len(s))
	for i, o := range s {
		if out[i] = o.Column; o.Desc {
			out[i] = "-" + o.Column
		}
	}
	return json.Marshal(out)
}

func strict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		if errors.Is(err, ErrInvalid) {
			return err
		}
		return fmt.Errorf("%w: %s", ErrInvalid, strings.TrimPrefix(err.Error(), "json: "))
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: more than one value", ErrInvalid)
	}
	return nil
}

// decodeTable reads the table of a view of slug, which may name another skill it has an approved need to read.
func decodeTable(raw json.RawMessage, slug string, needs []string) (*Table, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var t Table
	if err := strict(raw, &t); err != nil {
		return nil, fmt.Errorf("table: %w", err)
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: table: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	if t.Skill == slug {
		t.Skill = ""
	}
	if t.Skill != "" && !slices.Contains(needs, skills.DBReadNeed+t.Skill) {
		return nil, bad("the view does not read skill %s; name it in reads", clip(t.Skill))
	}
	if t.File == "" {
		t.File = defaultFile
	}
	if !agentdata.ValidFile(t.File) {
		return nil, bad("%v", agentdata.FileError(t.File))
	}
	t.Title = textcap.Line(t.Title, maxLabel)
	if t.Key != "" && !columnRe.MatchString(t.Key) {
		return nil, bad("key is not a column")
	}
	if err := checkPart(t.Table, t.Columns, t.Order, t.Search, t.Filter); err != nil {
		return nil, err
	}
	if err := checkLine(t.Row, t.Columns); err != nil {
		return nil, err
	}
	if len(t.Where) > maxWhere {
		return nil, bad("where takes at most %d columns", maxWhere)
	}
	for c, v := range t.Where {
		if !columnRe.MatchString(c) {
			return nil, bad("where has a bad column %s", clip(c))
		}
		switch x := v.(type) {
		case bool, float64:
		case string:
			if utf8.RuneCountInString(x) > maxText {
				return nil, bad("the value of %s is too long", c)
			}
		default:
			return nil, bad("the value of %s is a string, a number or a boolean", c)
		}
	}
	if c := t.Child; c != nil {
		if t.Key == "" {
			return nil, bad("child needs key, the column its rows point to")
		}
		if !columnRe.MatchString(c.Parent) {
			return nil, bad("child needs parent, the column that holds the key")
		}
		c.Title = textcap.Line(c.Title, maxLabel)
		if err := checkPart(c.Table, c.Columns, c.Order, c.Search, c.Filter); err != nil {
			return nil, fmt.Errorf("child: %w", err)
		}
		if err := checkLine(c.Row, c.Columns); err != nil {
			return nil, fmt.Errorf("child: %w", err)
		}
	}
	return &t, nil
}

// checkLine wants the columns of a line among those of its table, since a page carries no others.
func checkLine(l *TableLine, cols []TableColumn) error {
	if l == nil {
		return nil
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: table: row: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	have := names(cols)
	for _, f := range []struct {
		name, column string
		needed       bool
	}{{"title", l.Title, true}, {"amount", l.Amount, true}, {"date", l.Date, false}, {"note", l.Note, false}, {"saved", l.Saved, false}} {
		switch {
		case f.column == "" && f.needed:
			return bad("%s is missing; it names the column", f.name)
		case f.column != "" && !slices.Contains(have, f.column):
			return bad("%s names %s, which is not one of the columns", f.name, clip(f.column))
		}
	}
	if l.Currency != "" && !currencyRe.MatchString(l.Currency) {
		return bad("currency is a code of three letters such as EUR, not %s", clip(l.Currency))
	}
	return nil
}

func checkPart(name string, cols []TableColumn, order Sort, search, filter []string) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: table: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	if !columnRe.MatchString(name) {
		return bad("table is the name of a table")
	}
	if len(cols) == 0 || len(cols) > maxColumns {
		return bad("columns takes 1 to %d of them", maxColumns)
	}
	seen := map[string]bool{}
	for i := range cols {
		c := &cols[i]
		if !columnRe.MatchString(c.Name) || seen[c.Name] {
			return bad("%s is not a column, or is named twice", clip(c.Name))
		}
		seen[c.Name] = true
		if c.Label = textcap.Line(c.Label, maxLabel); c.Label == "" {
			c.Label = textcap.Line(c.Name, maxLabel)
		}
		if c.Kind == "" {
			c.Kind = kinds[0]
		}
		if !slices.Contains(kinds, c.Kind) {
			return bad("the kind of %s is one of %s", c.Name, strings.Join(kinds, ", "))
		}
	}
	if len(order) > maxColumns || len(search) > maxColumns || len(filter) > maxColumns {
		return bad("order, search and filter take at most %d columns", maxColumns)
	}
	for _, o := range order {
		if !columnRe.MatchString(o.Column) {
			return bad("order has a bad column %s", clip(o.Column))
		}
	}
	for _, n := range slices.Concat(search, filter) {
		if !columnRe.MatchString(n) {
			return bad("search or filter has a bad column %s", clip(n))
		}
	}
	for _, n := range filter {
		if !seen[n] {
			return bad("filter names %s, which is not one of the columns", clip(n))
		}
	}
	return nil
}

func clip(s string) string { return fmt.Sprintf("%q", textcap.Line(s, 64)) }

func names(cols []TableColumn) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return out
}

func (t Table) owner(slug string) agentdata.Owner {
	if t.Skill != "" {
		slug = t.Skill
	}
	return agentdata.Owner{Kind: "skill", ID: slug}
}

// check asks for one row, so a name that is not in the schema fails the view and not the owner who opens the table.
func (t Table) check(ctx context.Context, st *agentdata.Store, slug string) error {
	q := t.query(nil)
	q.Limit = 1
	for _, c := range t.Filter {
		q.Where = append(q.Where, agentdata.RowFilter{Column: c, Op: "empty"})
	}
	if _, err := st.Page(ctx, t.owner(slug), t.File, withSearch(q)); err != nil {
		return err
	}
	if t.Child == nil {
		return nil
	}
	c := t.Child.query(nil)
	c.Limit = 1
	_, err := st.Page(ctx, t.owner(slug), t.File, withSearch(c))
	return err
}

func withSearch(q agentdata.PageQuery) agentdata.PageQuery {
	if len(q.SearchIn) > 0 {
		q.Search = "x"
	}
	return q
}

func (t Table) query(order []agentdata.RowOrder) agentdata.PageQuery {
	q := agentdata.PageQuery{Table: t.Table, Columns: names(t.Columns), Key: t.Key, SearchIn: t.Search, Order: order}
	for _, c := range sortedKeys(t.Where) {
		q.Where = append(q.Where, agentdata.RowFilter{Column: c, Op: "is", Value: t.Where[c]})
	}
	if order == nil {
		q.Order = t.Order
	}
	return q
}

func (c Child) query(parent any) agentdata.PageQuery {
	if parent == nil {
		parent = ""
	}
	return agentdata.PageQuery{Table: c.Table, Columns: names(c.Columns), SearchIn: c.Search, Order: c.Order, Where: []agentdata.RowFilter{{Column: c.Parent, Op: "is", Value: parent}}}
}
