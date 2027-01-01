package views

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

func TestDecodeTableRefuses(t *testing.T) {
	const ok = `"table":"orders","columns":["id"]`
	if tb, err := decodeTable(json.RawMessage(`{`+ok+`}`), "shop", nil); err != nil || tb.File != "main" || tb.Columns[0] != (TableColumn{Name: "id", Label: "id", Kind: "text"}) {
		t.Fatalf("%+v %v", tb, err)
	}
	for name, raw := range map[string]string{
		"an unknown field":           `{` + ok + `,"sql":"SELECT 1"}`,
		"no table":                   `{"columns":["id"]}`,
		"SQL for a table":            `{"table":"(SELECT 1)","columns":["id"]}`,
		"SQL for a column":           `{"table":"orders","columns":["sum(x)"]}`,
		"a column twice":             `{"table":"orders","columns":["id","id"]}`,
		"no columns":                 `{"table":"orders","columns":[]}`,
		"a kind":                     `{"table":"orders","columns":[{"name":"id","kind":"html"}]}`,
		"an unknown column field":    `{"table":"orders","columns":[{"name":"id","html":"x"}]}`,
		"an order":                   `{` + ok + `,"order":"id desc"}`,
		"a filter not shown":         `{` + ok + `,"filter":["x"]}`,
		"a list in where":            `{` + ok + `,"where":{"id":[1]}}`,
		"a bad file":                 `{` + ok + `,"file":"../kv"}`,
		"a child without a key":      `{` + ok + `,"child":{"table":"lines","parent":"order_id","columns":["id"]}}`,
		"a child without its parent": `{` + ok + `,"key":"id","child":{"table":"lines","columns":["id"]}}`,
		"a skill it may not read":    `{` + ok + `,"skill":"bank"}`,
		"two values":                 `{` + ok + `}{}`,
	} {
		if _, err := decodeTable(json.RawMessage(raw), "shop", []string{"db", "db:read:other"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := decodeTable(json.RawMessage(`{`+ok+`,"skill":"other"}`), "shop", []string{"db:read:other"}); err != nil {
		t.Fatal(err)
	}
}

func TestTheLineOfARowNamesColumnsOfItsTable(t *testing.T) {
	table := func(row, child string) string {
		return `{"table":"purchases","key":"id","columns":["ts","shop","total"],"row":` + row + `,"child":{"table":"lines","parent":"purchase","columns":["name","sum"],"row":` + child + `}}`
	}
	const row, child = `{"date":"ts","title":"shop","amount":"total","currency":"EUR"}`, `{"title":"name","amount":"sum"}`
	if tb, err := decodeTable(json.RawMessage(table(row, child)), "shop", nil); err != nil || tb.Row.Date != "ts" || tb.Child.Row.Amount != "sum" {
		t.Fatalf("%+v %v", tb, err)
	}
	for raw, want := range map[string]string{
		table(`{"title":"shop","amount":"price"}`, child):                   `amount names "price"`,
		table(`{"title":"shop","amount":"total","note":"count"}`, child):    `note names "count"`,
		table(`{"title":"shop","amount":"total","saved":"less"}`, child):    `saved names "less"`,
		table(`{"title":"shop","amount":"total","date":"day"}`, child):      `date names "day"`,
		table(`{"amount":"total"}`, child):                                  `title is missing`,
		table(`{"title":"shop"}`, child):                                    `amount is missing`,
		table(`{"title":"shop","amount":"total","currency":"euro"}`, child): `not "euro"`,
		table(`{"title":"shop","amount":"total","picture":"total"}`, child): `picture`,
		table(row, `{"title":"name","amount":"total"}`):                     `amount names "total"`,
	} {
		if _, err := decodeTable(json.RawMessage(raw), "shop", nil); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestDecodeWidgetWantsEveryDeclaredSize(t *testing.T) {
	v := view{slug: "shop", Name: "a", View: &scripthost.ViewSpec{Kind: "widget", Sizes: []string{"s", "m"}}}
	one := func(size string) string {
		return `{"size":"` + size + `","definition":{"title":"A","face":{"big":"1"}}}`
	}
	if d, _, _, err := decodeWidget(json.RawMessage(`[`+one("s")+`,`+one("m")+`]`), v); err != nil || len(d) != 2 {
		t.Fatal(d, err)
	}
	for _, raw := range []string{`[` + one("s") + `]`, `[` + one("s") + `,` + one("s") + `]`, `[` + one("s") + `,{"size":"m","definition":{"title":"A","html":"<b>"}}]`, `{}`, `null`, ``} {
		if _, _, _, err := decodeWidget(json.RawMessage(raw), v); err == nil {
			t.Errorf("took %s", raw)
		}
	}
}

func TestSizesKeepTheSameValues(t *testing.T) {
	v := view{slug: "shop", Name: "a", View: &scripthost.ViewSpec{Kind: "widget", Sizes: []string{"s", "m"}}}
	two := func(s, m string) json.RawMessage {
		return json.RawMessage(`[{"size":"s","state":` + s + `,"definition":{"title":"A","face":{"big":"1"}}},{"size":"m","state":` + m + `,"definition":{"title":"A","face":{"big":"1"}}}]`)
	}
	if _, _, states, err := decodeWidget(two(`{"n":1}`, `{"n":1}`), v); err != nil || states["n"] != 1.0 {
		t.Fatal(states, err)
	}
	for _, m := range []string{`{"n":2}`, `{}`, `{"n":[]}`} {
		if _, _, _, err := decodeWidget(two(`{"n":1}`, m), v); err == nil {
			t.Error("took " + m)
		}
	}
}

func FuzzDecode(f *testing.F) {
	for _, s := range []string{
		`[{"size":"s","definition":{"title":"A","face":{"big":"1"}},"table":{"table":"orders","key":"id","columns":["id",{"name":"at","kind":"date"}],"order":["-at"],"where":{"id":1},"child":{"table":"l","parent":"p","columns":["id"],"order":"id"}}}]`,
		`[{"key":"a","kind":"card","title":"A","offers":[{"key":"b","title":"B"}],"table":{"table":"orders","columns":["id"],"row":{"title":"id","amount":"id","currency":"EUR"}}}]`,
		`[{"size":"s","state":{"open":false,"n":1,"tab":"day"},"definition":{"title":"A","face":{"big":"1","buttons":[{"label":"B","action":"state:n?step=1&max=3"}]}}}]`,
		`[null]`,
	} {
		f.Add([]byte(s))
	}
	needs := []string{"db", "db:read:other"}
	f.Fuzz(func(t *testing.T, raw []byte) {
		v := view{slug: "shop", Name: "a", Needs: needs, View: &scripthost.ViewSpec{Kind: "widget", Sizes: []string{"s"}}}
		_, tables, states, err := decodeWidget(raw, v)
		if err == nil {
			reread(t, tables, needs)
			if kept, err := json.Marshal(states); err != nil || len(states) > widgetdef.MaxStates {
				t.Fatalf("%v %s", err, kept)
			}
		}
		items, tree, byKey, err := decodeWallet(raw, v)
		if err != nil {
			return
		}
		reread(t, byKey, needs)
		if keys := drawnKeys(tree); len(keys) != len(items) {
			t.Fatalf("%d keys of %d items", len(keys), len(items))
		}
	})
}

// reread checks that a table that passed is stored and read back as the same one, and names nothing but names.
func reread(t *testing.T, tables map[string]*Table, needs []string) {
	t.Helper()
	for k, tb := range tables {
		b, err := encode(tb)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeTable(json.RawMessage(b), "shop", needs)
		if err != nil {
			t.Fatalf("%s: %s: %v", k, b, err)
		}
		if b2, _ := encode(got); b2 != b {
			t.Fatalf("%s became %s", b, b2)
		}
		q := tb.query(nil)
		if slices.ContainsFunc(q.Columns, func(c string) bool { return strings.ContainsAny(c, "\"' ;()") }) {
			t.Fatalf("%q", q.Columns)
		}
	}
}
