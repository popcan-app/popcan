package widgetdef_test

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

func TestTheNinePanelLinksStayAsTheyWere(t *testing.T) {
	if len(widgetdef.Pages) != 9 {
		t.Fatal(widgetdef.Pages)
	}
	for _, p := range widgetdef.Pages {
		path, ok := widgetdef.OpenPage("open:" + p)
		if !ok || path != p {
			t.Fatalf("%s: %q %v", p, path, ok)
		}
		l, err := widgetdef.ParseLink("open:" + p)
		if err != nil || l.IsPage() || l.String() != "open:"+p {
			t.Fatalf("%s: %+v %v", p, l, err)
		}
	}
	for _, bad := range []string{"open:/", "open:/home", "open:wallet", "open:/wallet/", "open:/Wallet", "open:https://example.com"} {
		if _, ok := widgetdef.OpenPage(bad); ok {
			t.Fatal(bad)
		}
	}
}

func TestPageLinks(t *testing.T) {
	for _, c := range []struct{ in, path string }{
		{"open:page:scan-docs/scan", "/pages/scan-docs/scan"},
		{"open:page:scan-docs/scan?mode=document", "/pages/scan-docs/scan?mode=document"},
		{"open:page:a/page_x-1?a=1&b=x.y_z-2&c=C", "/pages/a/page_x-1?a=1&b=x.y_z-2&c=C"},
		{"open:page:a/p?" + pairs(8), "/pages/a/p?" + pairs(8)},
	} {
		l, err := widgetdef.ParseLink(c.in)
		if err != nil || !l.IsPage() || l.Path() != c.path || l.String() != c.in {
			t.Fatalf("%s: %+v %v", c.in, l, err)
		}
		if path, ok := widgetdef.OpenPage(c.in); !ok || path != c.path {
			t.Fatal(c.in, path)
		}
	}
}

func pairs(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = string(rune('a'+i)) + "=v"
	}
	return strings.Join(parts, "&")
}

var badLinks = []string{
	"open:page:",
	"open:page:docs",
	"open:page:docs/",
	"open:page:/scan",
	"open:page:Docs/scan",
	"open:page:1docs/scan",
	"open:page:docs-/scan",
	"open:page:types/scan",
	"open:page:docs/-scan",
	"open:page:docs/sc an",
	"open:page:docs/scan/more",
	"open:page:docs/scan?",
	"open:page:docs/scan?mode",
	"open:page:docs/scan?mode=",
	"open:page:docs/scan?Mode=a",
	"open:page:docs/scan?_m=a",
	"open:page:docs/scan?mode=a b",
	"open:page:docs/scan?mode=a%20b",
	"open:page:docs/scan?mode=a/b",
	"open:page:docs/scan?mode=a&",
	"open:page:docs/scan?mode=a&&b=c",
	"open:page:docs/scan?b=1&a=2",
	"open:page:docs/scan?a=1&a=2",
	"open:page:docs/scan?mode=a=b",
	"open:page:docs/scan?mode=" + strings.Repeat("x", 65),
	"open:page:docs/" + strings.Repeat("x", 65),
	"open:page:docs/scan?" + pairs(9),
	"open:page:docs/scan#x",
	"open:page:https://example.com/x",
	"open:page:docs/scan?next=https://example.com",
	"open:page:docs/scan?mode=déjà",
	"open:page:docs/scan?mode=a\n",
}

func TestBadPageLinksAreRefused(t *testing.T) {
	for _, in := range badLinks {
		_, err := widgetdef.ParseLink(in)
		var le *widgetdef.LinkError
		if !errors.Is(err, widgetdef.ErrLink) || !errors.As(err, &le) {
			t.Fatalf("%q: %v", in, err)
		}
		if strings.Contains(le.Hint, "example") {
			t.Fatalf("%q: the hint repeats the link: %s", in, le.Hint)
		}
		if _, ok := widgetdef.OpenPage(in); ok {
			t.Fatal(in)
		}
	}
}

func TestTheSchemaPatternAgreesWithParseLink(t *testing.T) {
	raw, err := os.ReadFile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs map[string]struct {
			Pattern string `json:"pattern"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	pattern := s.Defs["openAction"].Pattern
	if pattern == "" {
		t.Fatal("no openAction in schema.json")
	}
	re := regexp.MustCompile(pattern)
	good := []string{"open:/wallet", "open:page:scan-docs/scan", "open:page:a/p?" + pairs(8), "open:page:docs/scan?mode=document"}
	for _, in := range good {
		if !re.MatchString(in) {
			t.Fatalf("the schema refuses %q", in)
		}
	}
	for _, in := range badLinks {
		if strings.Contains(in, "types/") || strings.Contains(in, "b=1&a=2") || strings.Contains(in, "a=1&a=2") {
			continue
		}
		if re.MatchString(in) {
			t.Fatalf("the schema takes %q", in)
		}
	}
}

func TestPageParamsDecideWhatALinkMayCarry(t *testing.T) {
	var d scripthost.PageParams
	if err := json.Unmarshal([]byte(`{"mode":["document","qr"],"id":"text"}`), &d); err != nil {
		t.Fatal(err)
	}
	if err := widgetdef.ValidParams(d); err != nil {
		t.Fatal(err)
	}
	back, _ := json.Marshal(d)
	if string(back) != `{"id":"text","mode":["document","qr"]}` {
		t.Fatal(string(back))
	}
	for in, ok := range map[string]bool{
		"open:page:m/p":                     true,
		"open:page:m/p?mode=qr":             true,
		"open:page:m/p?id=42&mode=document": true,
		"open:page:m/p?mode=photo":          false,
		"open:page:m/p?other=1":             false,
	} {
		l, err := widgetdef.ParseLink(in)
		if err != nil {
			t.Fatal(in, err)
		}
		if err := widgetdef.CheckParams(d, l); (err == nil) != ok {
			t.Fatal(in, err)
		}
	}
	var none scripthost.PageParams
	l, _ := widgetdef.ParseLink("open:page:m/p?mode=qr")
	if widgetdef.CheckParams(none, l) == nil {
		t.Fatal("a page without params took one")
	}
	for _, bad := range []string{`{"Mode":"text"}`, `{"m":[]}`, `{"m":["a b"]}`, `{"m":"any"}`, `{"m":3}`} {
		var d scripthost.PageParams
		if json.Unmarshal([]byte(bad), &d) == nil && widgetdef.ValidParams(d) == nil {
			t.Fatal(bad)
		}
	}
}

func TestAFaceTakesPageLinksWhereItTakesOpen(t *testing.T) {
	ok := `{"title":"Docs","face":{"title":"Scanned","buttons":[{"label":"Scan","action":"open:page:scan-docs/scan?mode=document"}]}}`
	if _, err := widgetdef.Parse(stored(t, ok)); err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(ok, "mode=document", "mode=a b", 1)
	_, err := widgetdef.Parse(stored(t, bad))
	var we *widgetdef.Error
	if !errors.As(err, &we) || we.Path != "face.buttons.0.action" || !strings.Contains(we.Hint, "value") {
		t.Fatal(err)
	}
	prompt := `{"title":"Docs","face":{"title":"Scanned"},"blocks":[{"type":"prompt","label":"Say","action":"open:page:scan-docs/scan"}]}`
	if _, err := widgetdef.Parse(stored(t, prompt)); err == nil {
		t.Fatal("a prompt took a link")
	}
}

func FuzzParseLink(f *testing.F) {
	for _, s := range append(badLinks, "open:/wallet", "open:page:scan-docs/scan?mode=document", "open:page:a/p?"+pairs(8)) {
		f.Add(s)
	}
	valid := regexp.MustCompile(`^open:page:[a-z][a-z0-9-]*/[A-Za-z0-9_][A-Za-z0-9_-]*(\?[a-z][A-Za-z0-9_]*=[A-Za-z0-9._-]+(&[a-z][A-Za-z0-9_]*=[A-Za-z0-9._-]+)*)?$`)
	f.Fuzz(func(t *testing.T, in string) {
		l, err := widgetdef.ParseLink(in)
		if err != nil {
			if l.Module != "" || l.Route != "" || l.Params != nil {
				t.Fatalf("a refused link came back with parts: %+v", l)
			}
			return
		}
		if l.String() != in {
			t.Fatalf("not canonical: %q became %q", in, l.String())
		}
		path := l.Path()
		if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, ":\\#%@ \t\r\n") {
			t.Fatalf("%q opens %q", in, path)
		}
		if l.IsPage() {
			if !valid.MatchString(in) || len(l.Params) > widgetdef.MaxLinkParams {
				t.Fatalf("%q", in)
			}
			for i := 1; i < len(l.Params); i++ {
				if l.Params[i-1].Key >= l.Params[i].Key {
					t.Fatalf("%q", in)
				}
			}
		}
	})
}
