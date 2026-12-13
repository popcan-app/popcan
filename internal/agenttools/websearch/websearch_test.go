package websearch_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/websearch"
)

func TestURL(t *testing.T) {
	u, ok := websearch.URL("duckduckgo", "  serverių   spinta vilnius ")
	if !ok || u != "https://html.duckduckgo.com/html/?q="+url.QueryEscape("serverių spinta vilnius") {
		t.Fatal(u)
	}
	for _, c := range [][2]string{{"yahoo", "x"}, {"bing", " "}, {"google", strings.Repeat("a", 501)}, {"bing", "\xff"}} {
		if _, ok := websearch.URL(c[0], c[1]); ok {
			t.Errorf("%q accepted", c)
		}
	}
}

func TestResults(t *testing.T) {
	ddg := []agenttools.Link{
		{Href: "https://html.duckduckgo.com/html/", Text: "DuckDuckGo"},
		{Href: "https://duckduckgo.com/l/?uddg=" + url.QueryEscape("https://www.varle.lt/serveriu-spintos/#top") + "&rut=abc", Text: "Serverių spintos | Varle.lt"},
		{Href: "https://duckduckgo.com/l/?uddg=" + url.QueryEscape("https://www.varle.lt/serveriu-spintos/"), Text: "dup"},
		{Href: "https://duckduckgo.com/l/?uddg=" + url.QueryEscape("javascript:alert(1)"), Text: "evil"},
		{Href: "https://shop.example/rack", Text: "Rack\u202e 42U"},
		{Href: "https://shop.example/empty", Text: ""},
	}
	got := websearch.Results("duckduckgo", ddg, 10)
	if len(got) != 2 || got[0].Href != "https://www.varle.lt/serveriu-spintos/" || got[1].Text != "Rack 42U" {
		t.Fatalf("%+v", got)
	}
	bing := []agenttools.Link{
		{Href: "https://www.bing.com/ck/a?!&&p=x&u=a1aHR0cHM6Ly93d3cuc2t5dGVjaC5sdC9yYWNrcw&ntb=1", Text: "Skytech racks"},
		{Href: "https://go.microsoft.com/fwlink", Text: "Privacy"},
	}
	if got := websearch.Results("bing", bing, 10); len(got) != 1 || got[0].Href != "https://www.skytech.lt/racks" {
		t.Fatalf("%+v", got)
	}
	google := []agenttools.Link{
		{Href: "https://www.google.com/url?q=https://baltesa.lt/x&sa=U", Text: "Baltesa"},
		{Href: "https://maps.google.lt/maps?q=x", Text: "Maps"},
		{Href: "https://policies.google.com/", Text: "Privacy"},
	}
	if got := websearch.Results("google", google, 10); len(got) != 1 || got[0].Href != "https://baltesa.lt/x" {
		t.Fatalf("%+v", got)
	}
	many := make([]agenttools.Link, 200)
	for i := range many {
		many[i] = agenttools.Link{Href: "https://shop.example/" + strings.Repeat("a", i+1), Text: "x"}
	}
	if got := websearch.Results("bing", many, 1000); len(got) != websearch.MaxLinks {
		t.Fatal(len(got))
	}
}

func FuzzResults(f *testing.F) {
	f.Add("https://duckduckgo.com/l/?uddg=https%3A%2F%2Fa.example%2F", "t")
	f.Fuzz(func(t *testing.T, href, text string) {
		for _, e := range websearch.EngineNames {
			for _, l := range websearch.Results(e, []agenttools.Link{{Href: href, Text: text}}, 5) {
				if !strings.HasPrefix(l.Href, "http") || strings.ContainsAny(l.Href+l.Text, "\x00\n\u202e") {
					t.Fatalf("%q", l)
				}
			}
		}
	})
}
