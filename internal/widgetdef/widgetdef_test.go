package widgetdef_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

var kitPath = filepath.Join("..", "..", "web", "vendor", "label", "ui", "src", "components", "widgets", "widget.schema.json")

type node = map[string]any

func load(t *testing.T, raw []byte) node {
	t.Helper()
	var n node
	if err := json.Unmarshal(raw, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func kitRaw(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(kitPath)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func resolved(t *testing.T, raw []byte) *jsonschema.Resolved {
	t.Helper()
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func enum(n node, name string) []string {
	var out []string
	for _, v := range n["$defs"].(node)[name].(node)["enum"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

func blocksByType(n node) map[string][]node {
	out := map[string][]node{}
	for _, b := range n["$defs"].(node)["block"].(node)["oneOf"].([]any) {
		props := b.(node)["properties"].(node)
		typ := props["type"].(node)["const"].(string)
		out[typ] = append(out[typ], props)
	}
	return out
}

func TestSchemaMatchesKit(t *testing.T) {
	kit := load(t, kitRaw(t))
	ours := load(t, widgetdef.Schema())
	enums := map[string][]string{
		"accent": widgetdef.Accents, "tone": widgetdef.Tones, "size": widgetdef.Sizes, "status": widgetdef.Statuses, "icon": widgetdef.Icons,
		"walletTone": widgetdef.WalletTones, "walletColor": widgetdef.WalletColors, "meterTone": widgetdef.MeterTones, "buttonVariant": widgetdef.ButtonVariants,
		"valueChartKind": widgetdef.ValueChartKinds, "chartKind": widgetdef.ChartKinds, "chartTone": widgetdef.ChartTones, "fieldKind": widgetdef.FieldKinds,
	}
	for name, want := range enums {
		if got := enum(kit, name); !slices.Equal(got, want) {
			t.Errorf("kit %s: %v, Go %v", name, got, want)
		}
		if name != "chartKind" && !slices.Equal(enum(ours, name), want) {
			t.Errorf("schema.json %s differs", name)
		}
	}
	caps := map[string]int{"id": widgetdef.MaxIDLength, "label": widgetdef.MaxLabelLength, "text": widgetdef.MaxTextLength}
	for name, want := range caps {
		if got := kit["$defs"].(node)[name].(node)["maxLength"].(float64); int(got) != want {
			t.Errorf("kit %s maxLength %v, Go %d", name, got, want)
		}
	}
	kb, ob := blocksByType(kit), blocksByType(ours)
	if got := slices.Sorted(maps.Keys(kb)); !slices.Equal(got, slices.Sorted(slices.Values(widgetdef.BlockTypes))) {
		t.Errorf("kit block types %v", got)
	}
	for typ, variants := range kb {
		var want, got []string
		for _, v := range variants {
			want = append(want, slices.Collect(maps.Keys(v))...)
		}
		for _, v := range ob[typ] {
			got = append(got, slices.Collect(maps.Keys(v))...)
		}
		slices.Sort(want)
		slices.Sort(got)
		want, got = slices.Compact(want), slices.Compact(got)
		if typ == "code" {
			want = []string{"caption", "ecLevel", "format", "label", "type", "value", "version"}
		}
		if typ == "prompt" {
			want = slices.DeleteFunc(want, func(k string) bool { return k == "via" })
		}
		if typ == "counter" {
			want = slices.DeleteFunc(want, func(k string) bool { return k == "undo" })
		}
		if typ == "reveal" {
			want = []string{"button", "fallback", "label", "secret", "type"}
		}
		if !slices.Equal(want, got) {
			t.Errorf("%s: kit %v, schema.json %v", typ, want, got)
		}
	}
	list := kb["list"][0]["items"].(node)
	if int(list["maxItems"].(float64)) != widgetdef.MaxListItems || !slices.Contains(slices.Collect(maps.Keys(list["items"].(node)["properties"].(node))), "image") {
		t.Errorf("list items: %v", list)
	}
}

var valid = []string{
	`{"title":"Points","icon":"coins","accent":"ok","tone":"tint","size":"m","mono":true,"blocks":[{"type":"stat","value":"18,450","unit":"pts","delta":"+120","ring":{"value":3,"max":4,"label":"Stamps"}},{"type":"chart","kind":"spark","values":[1,2,3],"label":"Points"}]}`,
	`{"title":"Parcels","blocks":[{"type":"list","maxItems":3,"empty":"None","items":[{"id":"a","title":"EX-1","detail":"Out","value":"Today","status":"warn","statusLabel":"Due","image":"asset:` + sha + `"}]}]}`,
	`{"title":"Spend","blocks":[{"type":"chart","kind":"stacked-bar","label":"Spend","labels":["Mon","Tue"],"startLabel":"Mon","endLabel":"Tue","series":[{"id":"food","label":"Food","tone":"ok","values":[1,2]}]}]}`,
	`{"title":"Codes","blocks":[{"type":"code","format":"qr","value":"https://example.com","ecLevel":"Q","version":3,"label":"Link"},{"type":"code","format":"ean13","value":"400638133393","label":"Card","caption":"Show at the till"}]}`,
	`{"title":"Promo","hideHeader":true,"flush":true,"blocks":[{"type":"image","src":"asset:` + sha + `","alt":"Milk"},{"type":"caption","title":"Milk","detail":"Until Sunday"},{"type":"updated","at":1700000000000,"by":"Agent"}]}`,
	`{"title":"Actions","blocks":[{"type":"row","blocks":[{"type":"progress","value":3,"max":4,"label":"Steps","variant":"mini"},{"type":"tier","name":"Gold","value":5,"max":10,"label":"To platinum","next":"Platinum"}]},{"type":"divider"},{"type":"button","label":"Top up","action":"card#topup","variant":"brand","fields":[{"kind":"number","name":"amount","label":"Amount","min":1,"max":100,"step":1,"unit":"EUR","required":true},{"kind":"switch","name":"now","label":"Now"}]},{"type":"cta","icon":"gift","text":"New offers","label":"Find","action":"card#refresh"}]}`,
	`{"version":1,"title":"Shots","blocks":[{"type":"shortcuts","items":[{"id":"a","label":"Run","icon":"play","action":"s#run","accent":"agent","title":"Run it"}]},{"type":"gallery","items":[{"id":"g","label":"Cart","src":"asset:` + sha + `","failed":true,"action":"run_abcdefghijklmnop"}]},{"type":"ring","value":2,"label":"Two"}]}`,
	`{"title":"Pass","blocks":[{"type":"wallet","pass":{"id":"gl","name":"Greenleaf","subtitle":"Gold","tone":"brand","color":"green","icon":"star","number":"4400 1234","balance":"18,450","unit":"pts","note":"Thanks","stamps":{"have":3,"of":10,"label":"Coffee"},"meter":{"value":40,"max":100,"label":"To gold","tone":"ok"},"code":{"format":"code128","value":"GL-4400","label":"Card"}}}]}`,
	`{"title":"Text","blocks":[{"type":"text","text":"Milk is cheaper until Sunday."}]}`,
	`{"title":"Empty","blocks":[{"type":"chart","kind":"spark","label":"x","values":[],"empty":"No data"},{"type":"list","items":[],"empty":"None"},{"type":"shortcuts","items":[]},{"type":"gallery","items":[]}]}`,
}

var invalid = []string{
	`{"title":"","blocks":[]}`,
	`{"title":"A","blocks":[{"type":"text"}]}`,
	`{"title":"A","blocks":[{"type":"text","text":"x","extra":1}]}`,
	`{"title":"A","blocks":[{"type":"marquee","text":"x"}]}`,
	`{"title":"A","blocks":[{"type":"image","src":"https://example.com/a.png","alt":""}]}`,
	`{"title":"A","blocks":[{"type":"image","src":"/media/` + sha + `","alt":""}]}`,
	`{"title":"A","blocks":[{"type":"code","kind":"qr","modules":["1"],"label":"x"}]}`,
	`{"title":"A","blocks":[{"type":"code","format":"qr","value":"x"}]}`,
	`{"title":"A","blocks":[{"type":"code","format":"qr","value":"x","ecLevel":"X","label":"x"}]}`,
	`{"title":"A","blocks":[{"type":"chart","kind":"pie","values":[],"label":"x"}]}`,
	`{"title":"A","blocks":[{"type":"list","items":[{"id":"a b","title":"x"}]}]}`,
	`{"title":"A","blocks":[{"type":"list","items":[{"id":"a","title":"x","status":"danger"}]}]}`,
	`{"title":"A","blocks":[{"type":"button","label":"Go","action":"go"}]}`,
	`{"title":"A","blocks":[{"type":"button","label":"Go","action":"https://example.com"}]}`,
	`{"title":"A","blocks":[{"type":"cta","icon":"rocket","text":"x","label":"x","action":"a#b"}]}`,
	`{"title":"A","blocks":[{"type":"progress","value":1,"max":-1,"label":"x"}]}`,
	`{"title":"A","blocks":[{"type":"wallet","pass":{"id":"gl","name":"G","stamps":{"have":21,"of":3,"label":"x"}}}]}`,
	`{"title":"A","icon":"cart","blocks":[]}`,
	`{"title":"A","blocks":[{"type":"chart","kind":"bar","values":[1],"label":"x","labels":["` + strings.Repeat("a", 33) + `"]}]}`,
	`{"title":"A","blocks":[{"type":"chart","kind":"spark","label":"x","empty":"No data"}]}`,
	`{"title":"A","blocks":[{"type":"chart","kind":"stacked-bar","label":"x","series":[{"id":"a","label":"A"}]}]}`,
	`{"title":"A","blocks":[{"type":"list"}]}`,
	`{"title":"A","blocks":[{"type":"shortcuts"}]}`,
	`{"title":"A","blocks":[{"type":"gallery"}]}`,
}

func stored(t *testing.T, def string) []byte {
	t.Helper()
	n := load(t, []byte(def))
	n["version"], n["id"] = 1, "w"
	raw, _ := json.Marshal(n)
	return raw
}

func TestSchemaAgreesWithParse(t *testing.T) {
	rs := resolved(t, widgetdef.Schema())
	for _, js := range valid {
		if err := rs.Validate(load(t, []byte(js))); err != nil {
			t.Errorf("schema refused %s: %v", js, err)
		}
		if _, err := widgetdef.Parse(stored(t, js)); err != nil {
			t.Errorf("Parse refused %s: %v", js, err)
		}
	}
	for _, js := range invalid {
		if err := rs.Validate(load(t, []byte(js))); err == nil {
			t.Errorf("schema took %s", js)
		}
		if _, err := widgetdef.Parse(stored(t, js)); !errors.Is(err, widgetdef.ErrInvalid) {
			t.Errorf("Parse took %s: %v", js, err)
		}
	}
}

func TestRenderMatchesKit(t *testing.T) {
	kit := resolved(t, kitRaw(t))
	for _, js := range valid {
		w, err := widgetdef.Parse(stored(t, js))
		if err != nil {
			t.Fatal(err)
		}
		v, err := widgetdef.Render(w)
		if err != nil {
			t.Fatalf("%s: %v", js, err)
		}
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "asset:") || strings.Contains(string(raw), `"format"`) {
			t.Errorf("stored form leaked: %s", raw)
		}
		if err := kit.Validate(load(t, raw)); err != nil {
			t.Errorf("kit schema refused %s: %v", raw, err)
		}
	}
}

func TestRenderEveryFormat(t *testing.T) {
	values := map[barcode.Format]string{
		barcode.QR: "hello", barcode.Aztec: "hello", barcode.PDF417: "hi", barcode.DataMatrix: "hello", barcode.Code128: "GL-4400", barcode.Code39: "GL4400",
		barcode.Code93: "GL4400", barcode.EAN13: "400638133393", barcode.EAN8: "9638507", barcode.UPCA: "03600029145", barcode.UPCE: "0123456",
		barcode.ITF: "123456", barcode.Codabar: "1234",
	}
	for _, f := range barcode.Formats {
		w := widgetdef.WidgetDefinition{Version: 1, ID: "w", Title: "T", Blocks: widgetdef.Blocks{&widgetdef.Code{Format: string(f), Value: values[f], Label: "Code"}}}
		if err := widgetdef.Check(&w, widgetdef.Stored); err != nil {
			t.Fatal(f, err)
		}
		v, err := widgetdef.Render(w)
		if err != nil {
			t.Fatal(f, err)
		}
		c := v.Blocks[0].(*widgetdef.Code)
		if c.Kind != map[bool]string{true: "barcode", false: "qr"}[barcode.Linear(f)] || (len(c.Modules) == 0 && len(c.Bars) == 0) {
			t.Errorf("%s: %+v", f, c)
		}
	}
	w := widgetdef.WidgetDefinition{Version: 1, ID: "w", Title: "T", Blocks: widgetdef.Blocks{&widgetdef.Code{Format: "qr", Value: "x", Version: 7, ECLevel: "H", Label: "Code"}}}
	v, err := widgetdef.Render(w)
	if err != nil || len(v.Blocks[0].(*widgetdef.Code).Modules) != 45 {
		t.Fatal(err)
	}
	if w.Blocks[0].(*widgetdef.Code).Value != "x" {
		t.Fatal("Render changed its input")
	}
}

func TestErrorPaths(t *testing.T) {
	cases := []struct{ js, path, code string }{
		{`{"version":1,"id":"w","title":"T","blocks":[{"type":"row","blocks":[{"type":"text","text":"x","bold":true}]}]}`, "blocks.0.blocks.0", "type"},
		{`{"version":1,"id":"w","title":"T","blocks":[{"type":"row","blocks":[{"type":"zap"}]}]}`, "blocks.0.blocks.0.type", "unknown_type"},
		{`{"version":1,"id":"w","title":"T","blocks":[{"type":"list","items":[{"id":"a","title":"` + strings.Repeat("x", 161) + `"}]}]}`, "blocks.0.items.0.title", "too_long"},
		{`{"version":1,"id":"w","title":"T","blocks":[{"type":"chart","kind":"stacked-bar","label":"x","series":[]}]}`, "blocks.0.series", "required"},
		{`{"version":1,"id":"w","title":"T","blocks":[{"type":"code","format":"itf","value":"123","label":"x"}]}`, "", ""},
		{`{"version":2,"id":"w","title":"T","blocks":[]}`, "version", "version"},
		{`{"version":1,"id":"w","title":"T","blocks":[{"type":"button","label":"x","action":"a#b","fields":[{"kind":"text","name":"__proto__","label":"x"}]}]}`, "blocks.0.fields.0.name", "reserved"},
	}
	for _, c := range cases {
		_, err := widgetdef.Parse([]byte(c.js))
		var e *widgetdef.Error
		if c.path == "" {
			if err != nil {
				t.Errorf("%s: %v", c.js, err)
			}
			continue
		}
		if !errors.As(err, &e) || e.Path != c.path || e.Code != c.code {
			t.Errorf("%s: want %s %s, got %v", c.js, c.path, c.code, err)
		}
	}
	_, err := widgetdef.Parse([]byte(`{"version":1,"id":"w","title":"T","blocks":[{"type":"stat","value":5}]}`))
	if err == nil || !strings.Contains(err.Error(), "field value must be a string; got a number") {
		t.Fatal(err)
	}
	w, _ := widgetdef.Parse([]byte(cases[4].js))
	_, err = widgetdef.Render(w)
	var e *widgetdef.Error
	if !errors.As(err, &e) || e.Path != "blocks.0" || e.Code != "code" || strings.Contains(err.Error(), "123") {
		t.Fatal(err)
	}
}

func TestBlockCaps(t *testing.T) {
	many := make(widgetdef.Blocks, 0, 33)
	for range 33 {
		many = append(many, &widgetdef.Row{Blocks: widgetdef.Blocks{&widgetdef.Divider{}}})
	}
	if err := widgetdef.CheckBlocks(many); err == nil {
		t.Fatal("66 blocks in rows accepted")
	}
	if err := widgetdef.CheckBlocks(many[:32]); err != nil {
		t.Fatal(err)
	}
}

func nested(depth int) string {
	return strings.Repeat(`{"type":"row","blocks":[`, depth) + `{"type":"divider"}` + strings.Repeat(`]}`, depth)
}

func TestDecoderCaps(t *testing.T) {
	cases := []struct {
		name, js, path, code string
	}{
		{"deep", `[` + nested(2000) + `]`, "blocks.0.blocks.0.blocks.0.blocks.0", "too_deep"},
		{"many", `[` + strings.TrimSuffix(strings.Repeat(`{"type":"divider"},`, 65), ",") + `]`, "blocks", "too_many"},
		{"many in rows", `[` + strings.TrimSuffix(strings.Repeat(`{"type":"row","blocks":[{"type":"divider"}]},`, 33), ",") + `]`, "blocks.32.blocks.0", "too_many_blocks"},
		{"large", `[{"type":"text","text":"` + strings.Repeat(" ", widgetdef.MaxRawBytes) + `"}]`, "blocks", "too_long"},
	}
	for _, c := range cases {
		start := time.Now()
		var bs widgetdef.Blocks
		err := json.Unmarshal([]byte(c.js), &bs)
		var e *widgetdef.Error
		if !errors.As(err, &e) || e.Path != c.path || e.Code != c.code {
			t.Errorf("%s: want %s %s, got %v", c.name, c.path, c.code, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s took %v", c.name, d)
		}
	}
	var bs widgetdef.Blocks
	if err := json.Unmarshal([]byte(`[`+nested(3)+`]`), &bs); err != nil || widgetdef.CheckBlocks(bs) != nil {
		t.Fatal(err)
	}
}

func TestDecode(t *testing.T) {
	var def struct {
		Title  string           `json:"title"`
		Blocks widgetdef.Blocks `json:"blocks"`
	}
	cases := []struct{ js, path, code string }{
		{`{"title":"T","blocks":[],"icons":"star"}`, "icons", "unknown_field"},
		{`{"title":"T","blocks":[{"type":"text","text":"x","bold":true}]}`, "blocks.0", "type"},
		{`{"title":"T","blocks":[` + nested(1000) + `]}`, "blocks.0.blocks.0.blocks.0.blocks.0", "too_deep"},
		{`{"title":"` + strings.Repeat("x", widgetdef.MaxArgsBytes) + `","blocks":[]}`, "", "too_long"},
	}
	for _, c := range cases {
		err := widgetdef.Decode([]byte(c.js), &def)
		var e *widgetdef.Error
		if !errors.As(err, &e) || e.Path != c.path || e.Code != c.code {
			t.Errorf("%.60s: want %s %s, got %v", c.js, c.path, c.code, err)
		}
	}
	if err := widgetdef.Decode([]byte(`{"title":"T","blocks":[{"type":"divider"}]}`), &def); err != nil || len(def.Blocks) != 1 {
		t.Fatal(err)
	}
}

func TestCodeBudget(t *testing.T) {
	big := func() widgetdef.Block {
		return &widgetdef.Code{Format: "qr", Value: "x", Version: 40, Label: "x"}
	}
	if err := widgetdef.CheckCodes(nil, widgetdef.Blocks{big(), big()}); err != nil {
		t.Fatal(err)
	}
	err := widgetdef.CheckCodes(nil, widgetdef.Blocks{big(), big(), &widgetdef.Row{Blocks: widgetdef.Blocks{big()}}})
	var e *widgetdef.Error
	if !errors.As(err, &e) || e.Path != "blocks.2.blocks.0" || e.Code != "too_large" {
		t.Fatal(err)
	}
}

func TestEmptyArraysRendered(t *testing.T) {
	w, err := widgetdef.Parse(stored(t, valid[len(valid)-1]))
	if err != nil {
		t.Fatal(err)
	}
	v, err := widgetdef.Render(w)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(v)
	if strings.Count(string(raw), `"values":[]`) != 1 || strings.Count(string(raw), `"items":[]`) != 3 {
		t.Fatal(string(raw))
	}
	var bs widgetdef.Blocks
	if err := json.Unmarshal([]byte(`[{"kind":"chart"},{"kind":"shortcuts"},{"kind":"gallery"}]`), &bs); err != nil {
		t.Fatal(err)
	}
	widgetdef.Titled(bs, "T")
	if err := widgetdef.CheckBlocks(bs); err != nil {
		t.Fatal(err)
	}
}

func TestLegacy(t *testing.T) {
	cases := []struct {
		js    string
		types []string
	}{
		{`[{"kind":"stat","value":"1","values":[1,2]}]`, []string{"stat", "chart"}},
		{`[{"kind":"stat"}]`, []string{"stat"}},
		{`[{"kind":"chart","chart":"pie","values":[1]}]`, []string{"chart"}},
		{`[{"kind":"text","text":"x","caption":"c"}]`, []string{"text", "caption"}},
		{`[{"kind":"progress","current":1,"max":2,"label":"L"}]`, []string{"progress"}},
		{`[{"kind":"gallery","shots":[{"id":"a","label":"b","run":"run_abcdefghijklmnop"}]}]`, []string{"gallery"}},
		{`[{"kind":"cta","text":"t","action":"Go","run":"s#f"}]`, []string{"cta"}},
		{`[{"kind":"list","items":[{"id":"a","title":"b","status":"danger"}]},{"type":"divider"}]`, []string{"list", "divider"}},
	}
	for _, c := range cases {
		var bs widgetdef.Blocks
		if err := json.Unmarshal([]byte(c.js), &bs); err != nil {
			t.Fatal(c.js, err)
		}
		widgetdef.Titled(bs, "Title")
		var got []string
		for _, b := range bs {
			got = append(got, b.Type())
		}
		if !slices.Equal(got, c.types) {
			t.Errorf("%s: %v", c.js, got)
		}
		if err := widgetdef.CheckBlocks(bs); err != nil {
			t.Errorf("%s: %v", c.js, err)
		}
	}
	var bs widgetdef.Blocks
	if err := json.Unmarshal([]byte(`[{"kind":"html"}]`), &bs); err == nil {
		t.Fatal("unknown legacy kind accepted")
	}
}

func TestActionsAndAssets(t *testing.T) {
	w, err := widgetdef.Parse(stored(t, valid[5]))
	if err != nil {
		t.Fatal(err)
	}
	if got := widgetdef.Actions(w.Face, w.Blocks); !slices.Equal(got, []string{"card#topup", "card#refresh"}) {
		t.Fatal(got)
	}
	w, _ = widgetdef.Parse(stored(t, valid[6]))
	if got := widgetdef.Actions(w.Face, w.Blocks); !slices.Equal(got, []string{"s#run", "run_abcdefghijklmnop"}) {
		t.Fatal(got)
	}
	if got := widgetdef.Assets(w.Face, w.Blocks); !slices.Equal(got, []string{sha}) {
		t.Fatal(got)
	}
}

func FuzzParse(f *testing.F) {
	for _, js := range valid {
		f.Add([]byte(`{"version":1,"id":"w",` + js[1:]))
	}
	f.Add([]byte(`{"version":1,"id":"w","title":"T","blocks":[{"kind":"chart","values":[1e400]}]}`))
	f.Add([]byte(`{"version":1,"id":"w","title":"T","blocks":[{"type":"row","blocks":[{"type":"row","blocks":[{"type":"row","blocks":[{"type":"row","blocks":[]}]}]}]}]}`))
	f.Add([]byte(`{"version":1,"id":"w","title":"T","blocks":[` + nested(500) + `]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		w, err := widgetdef.Parse(raw)
		if err != nil {
			if !errors.Is(err, widgetdef.ErrInvalid) {
				t.Fatalf("untyped error %v", err)
			}
			return
		}
		again, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := widgetdef.Parse(again); err != nil {
			t.Fatalf("round trip: %v", err)
		}
		if v, err := widgetdef.Render(w); err == nil {
			if widgetdef.Check(&v, widgetdef.View) != nil {
				t.Fatal("rendered widget fails the view check")
			}
		} else if !errors.Is(err, widgetdef.ErrInvalid) {
			t.Fatalf("untyped render error %v", err)
		}
	})
}

func FuzzParseBlocks(f *testing.F) {
	f.Add(`[{"kind":"stat","value":"1","values":[1,2]}]`)
	f.Add(`[{"kind":"list","items":[{"id":"a","title":"b","status":"danger"}]}]`)
	f.Add(`[{"kind":"shortcuts","shortcuts":[{"id":"a","label":"b","icon":"cart","run":"s#f"}]}]`)
	f.Add(`[{"type":"code","format":"ean13","value":"400638133393","label":"x"}]`)
	f.Add(`[{"type":"row","blocks":[{"kind":"cta","text":"t","action":"a","run":"s#f"}]}]`)
	f.Add(`[` + nested(500) + `]`)
	f.Fuzz(func(t *testing.T, s string) {
		var bs widgetdef.Blocks
		if json.Unmarshal([]byte(s), &bs) != nil || widgetdef.CheckBlocks(bs) != nil {
			return
		}
		n := 0
		var count func(widgetdef.Blocks)
		count = func(bs widgetdef.Blocks) {
			for _, b := range bs {
				n++
				if r, ok := b.(*widgetdef.Row); ok {
					count(r.Blocks)
				}
			}
		}
		count(bs)
		if n > widgetdef.MaxBlocks {
			t.Fatal("too many blocks accepted")
		}
	})
}
