package declare

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const shop = "com.shop.example"

func parse(t *testing.T, raw string) (Declared, error) {
	t.Helper()
	return Parse(json.RawMessage(raw), shop, []string{"com.mail.example"})
}

func must(t *testing.T, raw string) Declared {
	t.Helper()
	d, err := parse(t, raw)
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return d
}

func TestParse(t *testing.T) {
	d := must(t, `[
		{"__popcan":"account","key":"shop","title":"Shop","sites":["shop.example"],"apps":["com.shop.example"]},
		{"__popcan":"secret","key":"pin","title":"Shop PIN"},
		{"__popcan":"card","key":"main-card"},
		{"__popcan":"network","transport":"cellular","country":"DE","exitCountry":"DE","inspect":false},
		{"__popcan":"network","app":"com.mail.example","transport":"offline"},
		{"__popcan":"media","camera":"disabled","microphone":"silent","audio":"muted","display":{"width":1080,"height":1920,"dpi":320}},
		{"__popcan":"backup","storage":["invoices/**/*.pdf"],"apps":[{"app":"","paths":["data/files/a.db"]}],"browserSessions":["work"]}
	]`)
	if len(d.Slots) != 3 || len(d.Networks) != 2 || len(d.Media) != 1 || d.Backup == nil {
		t.Fatalf("%+v", d)
	}
	if s, _ := d.Slot("shop"); !slices.Equal(s.Fields, []string{"login", "password"}) {
		t.Fatalf("an account has a login and a password by default: %+v", s)
	}
	if s, _ := d.Slot("pin"); !slices.Equal(s.Fields, []string{"Shop PIN"}) || !slices.Equal(s.Apps, []string{shop}) {
		t.Fatalf("%+v", s)
	}
	if n := d.Networks[1]; n.App != shop || n.WhenUnavailable != WhenBlock {
		t.Fatalf("no exit must mean no traffic unless the skill says otherwise: %+v", n)
	}
	if d.Backup.NoDatabases {
		t.Fatal("databases are in backups by default")
	}
	if back := Decode(d.Encode()); !reflect.DeepEqual(back, d) {
		t.Fatalf("%+v\n%+v", back, d)
	}
	if got := len(d.Missed()); got != 5 {
		t.Fatalf("missed %v", d.Missed())
	}
	for _, l := range d.Missed() {
		if !slices.Contains(d.Words(), l) {
			t.Fatalf("%q is not shown", l)
		}
	}
}

func TestHooks(t *testing.T) {
	d := must(t, `[
		{"__popcan":"onMail","run":"invoice","title":"New invoice","from":"billing@shop.example","words":["invoice","receipt"]},
		{"__popcan":"onNotification","run":"ordered","words":"order"},
		{"__popcan":"onSms","run":"parcel","from":["DHL"]},
		{"__popcan":"onCall","run":"called","words":["call back"]},
		{"__popcan":"onAppUpdated","run":"check","app":"com.mail.example"}
	]`)
	if len(d.Hooks) != 5 || d.Hooks[0].Key() != "app-updated:com.mail.example:check" {
		t.Fatalf("%+v", d.Hooks)
	}
	if i := slices.IndexFunc(d.Hooks, func(h DeclaredHook) bool { return h.Run == "ordered" }); d.Hooks[i].App != shop {
		t.Fatalf("a hook without an app is about the skill's own: %+v", d.Hooks[i])
	}
	if back := Decode(d.Encode()); !reflect.DeepEqual(back, d) {
		t.Fatalf("%+v\n%+v", back, d)
	}
	words := strings.Join(d.Words(), "\n")
	for _, want := range []string{`Starts invoice on a mail from billing@shop.example with "invoice" or "receipt" and gives it the text`, "Starts check on an update of com.mail.example", "Starts called on a call is written down"} {
		if !strings.Contains(words, want) {
			t.Errorf("%q is not in\n%s", want, words)
		}
	}
	wider := must(t, `[{"__popcan":"onMail","run":"invoice","from":["@shop.example"],"words":["invoice","receipt"]}]`)
	if got := Widens(d, wider); len(got) != 1 {
		t.Fatalf("another sender does not wait for the owner: %q", got)
	}
	if got := Widens(d, must(t, `[]`)); len(got) != 0 {
		t.Fatalf("a hook that goes away waits for the owner: %q", got)
	}
	for name, raw := range map[string]string{
		"all mail":             `[{"__popcan":"onMail","run":"a"}]`,
		"another app":          `[{"__popcan":"onNotification","run":"a","app":"com.bank.example"}]`,
		"another app updated":  `[{"__popcan":"onAppUpdated","run":"a","app":"com.bank.example"}]`,
		"no function":          `[{"__popcan":"onSms","from":"DHL"}]`,
		"a function elsewhere": `[{"__popcan":"onSms","run":"other.fn","from":"DHL"}]`,
		"the same twice":       `[{"__popcan":"onSms","run":"a","from":"DHL"},{"__popcan":"onSms","run":"a","from":"UPS"}]`,
		"an unknown field":     `[{"__popcan":"onSms","run":"a","from":"DHL","all":true}]`,
		"a number":             `[{"__popcan":"onSms","run":"a","from":7}]`,
		"hidden title":         "[{\"__popcan\":\"onSms\",\"run\":\"a\",\"from\":\"DHL\",\"title\":\"Sh\\u202eop\"}]",
	} {
		if d, err := parse(t, raw); !errors.Is(err, ErrInvalid) || !d.Empty() {
			t.Errorf("%s: %v %+v", name, err, d)
		}
	}
	var many []string
	for i := range MaxHooks + 1 {
		many = append(many, `{"__popcan":"onSms","run":"a`+strings.Repeat("a", i)+`","from":"DHL"}`)
	}
	if _, err := parse(t, "["+strings.Join(many, ",")+"]"); !errors.Is(err, ErrInvalid) {
		t.Errorf("too many hooks: %v", err)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, raw := range map[string]string{
		"not a list":            `{}`,
		"not made by a helper":  `[{"key":"a"}]`,
		"unknown kind":          `[{"__popcan":"root"}]`,
		"unknown field":         `[{"__popcan":"account","key":"a","value":"hunter2"}]`,
		"key":                   `[{"__popcan":"account","key":"A b"}]`,
		"another app":           `[{"__popcan":"account","key":"a","apps":["com.bank.example"]}]`,
		"another app's network": `[{"__popcan":"network","app":"com.bank.example"}]`,
		"site with a path":      `[{"__popcan":"account","key":"a","sites":["shop.example/login"]}]`,
		"a kept code":           `[{"__popcan":"account","key":"a","fields":["code"]}]`,
		"hidden title":          "[{\"__popcan\":\"account\",\"key\":\"a\",\"title\":\"Sh\\u202eop\"}]",
		"same key, other slot":  `[{"__popcan":"account","key":"a"},{"__popcan":"secret","key":"a"}]`,
		"two networks":          `[{"__popcan":"network"},{"__popcan":"network"}]`,
		"country":               `[{"__popcan":"network","country":"Germany"}]`,
		"offline with an exit":  `[{"__popcan":"network","transport":"offline","exitTag":"home"}]`,
		"when without an exit":  `[{"__popcan":"network","whenUnavailable":"direct"}]`,
		"camera":                `[{"__popcan":"media","camera":"on"}]`,
		"display":               `[{"__popcan":"media","display":{"width":1,"height":1,"dpi":1}}]`,
		"parent storage":        `[{"__popcan":"backup","storage":["../other/*"]}]`,
		"absolute storage":      `[{"__popcan":"backup","storage":["/etc/passwd"]}]`,
		"hidden storage":        `[{"__popcan":"backup","storage":["a/.git/*"]}]`,
		"parent app path":       `[{"__popcan":"backup","apps":[{"paths":["data/../../x"]}]}]`,
		"too long app path":     `[{"__popcan":"backup","apps":[{"paths":["data` + strings.Repeat("/aaaaaaaaa", 100) + `"]}]}]`,
		"another root":          `[{"__popcan":"backup","apps":[{"paths":["system/build.prop"]}]}]`,
		"browser session":       `[{"__popcan":"backup","browserSessions":["../a"]}]`,
		"two backups":           `[{"__popcan":"backup"},{"__popcan":"backup"}]`,
		"too long":              `["` + strings.Repeat("a", MaxRaw) + `"]`,
	} {
		if d, err := parse(t, raw); !errors.Is(err, ErrInvalid) || !d.Empty() {
			t.Errorf("%s: %v %+v", name, err, d)
		}
	}
	if _, err := Parse(json.RawMessage(`[{"__popcan":"network"}]`), "", nil); err == nil {
		t.Fatal("a skill without an app must name one")
	}
}

func TestWidens(t *testing.T) {
	base := `{"__popcan":"account","key":"shop","fields":["login","password"],"sites":["shop.example"],"apps":["com.shop.example"]}`
	for _, c := range []struct {
		name, old, next string
		want            int
	}{
		{"nothing changes", `[` + base + `]`, `[` + base + `]`, 0},
		{"a new slot", `[]`, `[` + base + `]`, 1},
		{"a slot goes away", `[` + base + `]`, `[]`, 0},
		{"fewer places", `[` + base + `]`, `[{"__popcan":"account","key":"shop","sites":["shop.example"]}]`, 0},
		{"one more app", `[` + base + `]`, `[{"__popcan":"account","key":"shop","sites":["shop.example"],"apps":["com.shop.example","com.mail.example"]}]`, 1},
		{"account turns into a card", `[` + base + `]`, `[{"__popcan":"card","key":"shop"}]`, 1},
		{"another title", `[` + base + `]`, `[{"__popcan":"account","key":"shop","title":"Your bank","sites":["shop.example"],"apps":["com.shop.example"]}]`, 1},
		{"offline", `[]`, `[{"__popcan":"network","transport":"offline"}]`, 0},
		{"back online", `[{"__popcan":"network","transport":"offline"}]`, `[]`, 1},
		{"direct instead of blocked", `[{"__popcan":"network","exitTag":"home"}]`, `[{"__popcan":"network","exitTag":"home","whenUnavailable":"direct"}]`, 2},
		{"not inspected", `[]`, `[{"__popcan":"network","inspect":false}]`, 1},
		{"camera off", `[]`, `[{"__popcan":"media","camera":"disabled"}]`, 0},
		{"camera back", `[{"__popcan":"media","camera":"disabled"}]`, `[{"__popcan":"media","camera":"onDemand"}]`, 2},
		{"one more path", `[{"__popcan":"backup","storage":["a/*"]}]`, `[{"__popcan":"backup","storage":["a/*","b/*"]}]`, 1},
		{"databases left out", `[]`, `[{"__popcan":"backup","databases":false}]`, 1},
	} {
		if got := Widens(must(t, c.old), must(t, c.next)); len(got) != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		glob, name string
		want       bool
	}{
		{"a.txt", "a.txt", true},
		{"*.txt", "x/a.txt", false},
		{"**/*.pdf", "a.pdf", true},
		{"invoices/**/*.pdf", "invoices/2026/01/a.pdf", true},
		{"invoices/**/*.pdf", "other/a.pdf", false},
		{"invoices/**", "invoices/a/b", true},
		{"invoices", "invoices/a", false},
	} {
		if got := Match(c.glob, c.name); got != c.want {
			t.Errorf("%s on %s = %v", c.glob, c.name, got)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`[{"__popcan":"account","key":"shop"}]`)
	f.Add(`[{"__popcan":"backup","storage":["a/**/*.pdf"],"apps":[{"paths":["data/files/a"]}]}]`)
	f.Add(`[{"__popcan":"network","exitTag":"home","whenUnavailable":"wait"}]`)
	f.Add(`[{"__popcan":"onMail","run":"invoice","from":"a@shop.example","words":["order"]}]`)
	f.Add(`[{"__popcan":"onNotification","run":"a"},{"__popcan":"onAppUpdated","run":"a"}]`)
	f.Fuzz(func(t *testing.T, raw string) {
		d, err := Parse(json.RawMessage(raw), shop, nil)
		if err != nil {
			if !d.Empty() {
				t.Fatal("a refused declaration declares nothing")
			}
			return
		}
		if len(Widens(d, d)) != 0 {
			t.Fatalf("%v widens itself", d.Words())
		}
		for _, w := range d.Words() {
			if strings.ContainsAny(w, "\r\n\x00") {
				t.Fatalf("%q is not one line", w)
			}
		}
		if d.Backup != nil {
			for _, g := range d.Backup.Storage {
				if strings.HasPrefix(g, "/") || strings.Contains("/"+g+"/", "/../") {
					t.Fatalf("%q leaves storage", g)
				}
			}
		}
		for _, h := range d.Hooks {
			if h.App == "" && len(h.From)+len(h.Words) == 0 || h.App != "" && h.App != shop {
				t.Fatalf("%+v is too wide", h)
			}
		}
		if !reflect.DeepEqual(Decode(d.Encode()).Words(), d.Words()) {
			t.Fatal("the stored form reads differently")
		}
	})
}
