package storetext

import (
	"reflect"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/textcap"
)

func TestBlocks(t *testing.T) {
	p := func(kind, text string) catalogue.Block { return catalogue.Block{Kind: kind, Text: text} }
	for name, tc := range map[string]struct {
		in   string
		want []catalogue.Block
	}{
		"plain lines":    {"One\n\nTwo three\n* a\n• b", []catalogue.Block{p("paragraph", "One"), p("paragraph", "Two three"), p("item", "a"), p("item", "b")}},
		"html":           {"<h2>New</h2><p>A <b>bold</b> app &amp; more</p><ul><li>One</li><li>Two<br>more</li></ul>", []catalogue.Block{p("heading", "New"), p("paragraph", "A bold app & more"), p("item", "One"), p("item", "Two"), p("paragraph", "more")}},
		"scripts go":     {"a<script>alert(1)</script><style>b{}</style><iframe src=x>c</iframe>d", []catalogue.Block{p("paragraph", "ad")}},
		"links go":       {`<a href="javascript:alert(1)" onclick="x()">press</a>`, []catalogue.Block{p("paragraph", "press")}},
		"escaped markup": {"&lt;img src=x onerror=alert(1)&gt;", []catalogue.Block{p("paragraph", "<img src=x onerror=alert(1)>")}},
		"controls go":    {"a\x00b\u202ec", []catalogue.Block{p("paragraph", "abc")}},
		"control item":   {"* \x01 a", []catalogue.Block{p("item", "a")}},
		"nothing":        {" <p> </p>\n", []catalogue.Block{}},
	} {
		if got := Blocks(tc.in, 1000); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := Blocks(strings.Repeat("word ", 1000), 10); len(got) != 1 || len(got[0].Text) > 10 {
		t.Error(got)
	}
}

func TestLink(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/a?b=c": "https://example.com/a?b=c", "\thttp://example.com\t": "http://example.com",
		"javascript:alert(1)": "", "https://user:pass@example.com": "", "https:///x": "", "//example.com": "", "https://example.com/\x1b": "", "data:text/html,x": "", "https:example.com": "", `https://example.com/"onload=`: "",
	} {
		if got := Link(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func FuzzBlocks(f *testing.F) {
	f.Add("<p>a</p><li>b", 5)
	f.Add("<script><p>x</script>&#0;", 100)
	f.Fuzz(func(t *testing.T, s string, most int) {
		if most < 0 || most > 10_000 {
			return
		}
		n := 0
		for _, b := range Blocks(s, most) {
			if b.Text == "" || textcap.Clean(b.Text, most) != b.Text || b.Kind != "heading" && b.Kind != "paragraph" && b.Kind != "item" {
				t.Fatalf("%+v", b)
			}
			n += len([]rune(b.Text))
		}
		if n > most {
			t.Fatal(n, most)
		}
	})
}

func FuzzLink(f *testing.F) {
	f.Add("https://example.com/")
	f.Fuzz(func(t *testing.T, s string) {
		if l := Link(s); l != "" && !strings.HasPrefix(l, "https://") && !strings.HasPrefix(l, "http://") {
			t.Fatal(l)
		}
	})
}
