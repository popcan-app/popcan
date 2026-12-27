package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

type askedWeb struct {
	fake.WebContent
	asked []fetch.BrowserRequest
	works []string
}

func (a *askedWeb) Fetch(ctx context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	a.asked = append(a.asked, req)
	id := ""
	if w, ok := work.From(ctx); ok {
		id = w.ID
	}
	a.works = append(a.works, id)
	return fetch.Answer(200, req.URL, map[string]string{"content-type": "text/html"}, []byte("<h1>Orders</h1>"), req.MaxBytes), nil
}

func publicFetch() *fetch.Client {
	return fetch.New(func(context.Context) fetch.Policy {
		return fetch.Policy{Allow: []string{"*"}, Deny: []string{"evil.example.com"}}
	})
}

func TestHTTPFetchViaTheBrowser(t *testing.T) {
	t.Parallel()
	web := &askedWeb{}
	box, err := toolbox.Default(toolbox.Deps{Fetch: publicFetch(), Web: web})
	if err != nil {
		t.Fatal(err)
	}
	may := toolbox.Caller{Kind: "token", ID: "tok_1", Can: scopes("net.fetch", "devices.control")}
	res, err := box.Call(t.Context(), may, "http_fetch", json.RawMessage(`{"url":"https://shop.example.com/","via":"browser"}`))
	if err != nil || !strings.HasSuffix(res.Text, "\n\n# Orders") || !strings.Contains(res.Text, `"format":"readable"`) {
		t.Fatal(err, res.Text)
	}
	if r := web.asked[0]; strings.Join(r.AllowHosts, " ") != "*" || strings.Join(r.DenyHosts, " ") != "evil.example.com" {
		t.Fatalf("%+v", r)
	}
	for args, c := range map[string]toolbox.Caller{
		`{"url":"https://shop.example.com/","via":"browser"}`:                             {Kind: "token", ID: "tok_2", Can: scopes("net.fetch")},
		`{"url":"https://evil.example.com/","via":"browser"}`:                             may,
		`{"url":"https://192.168.1.1/","via":"browser"}`:                                  may,
		`{"url":"http://shop.example.com/","via":"browser"}`:                              may,
		`{"url":"https://shop.example.com/","via":"browser","headers":{"cookie":"a"}}`:    may,
		`{"url":"https://shop.example.com/","via":"browser","headers":{"Sec-Fetch":"a"}}`: may,
	} {
		if _, err := box.Call(t.Context(), c, "http_fetch", json.RawMessage(args)); err == nil {
			t.Errorf("%s went out", args)
		}
	}
	if len(web.asked) != 1 {
		t.Fatalf("the browser was asked %d times", len(web.asked))
	}
}

func TestHTTPFetchViaTheBrowserIsClosedWithTheScreensText(t *testing.T) {
	t.Parallel()
	web := &askedWeb{}
	box, err := toolbox.Default(toolbox.Deps{Fetch: publicFetch(), Web: web, ScreenText: func(context.Context) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := box.Call(t.Context(), toolbox.Caller{Kind: "owner"}, "http_fetch", json.RawMessage(`{"url":"https://shop.example.com/","via":"browser"}`)); !errors.Is(err, toolbox.ErrScreenText) || len(web.asked) != 0 {
		t.Fatal(err, len(web.asked))
	}
}

func TestHTTPFetchTakesTheDisplayTheCallerHolds(t *testing.T) {
	t.Parallel()
	web := &askedWeb{}
	works := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	box, err := toolbox.Default(toolbox.Deps{Fetch: publicFetch(), Web: web, Works: works})
	if err != nil {
		t.Fatal(err)
	}
	c := toolbox.Caller{Kind: "token", ID: "tok_1", Can: scopes("net.fetch", "devices.control")}
	args := json.RawMessage(`{"url":"https://shop.example.com/","via":"browser"}`)
	if _, err := box.Call(t.Context(), c, "http_fetch", args); err != nil {
		t.Fatal(err)
	}
	w, err := works.Begin(work.KindMCP, "token:tok_1", "x", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := works.Acquire(t.Context(), w, work.Need{DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := box.Call(t.Context(), c, "http_fetch", args); err != nil {
		t.Fatal(err)
	}
	if web.works[0] != "" || web.works[1] != w.ID {
		t.Fatalf("%q, held %s", web.works, w.ID)
	}
}

func TestHTTPFetchWithoutAPolicyRefuses(t *testing.T) {
	t.Parallel()
	box, err := toolbox.Default(toolbox.Deps{Web: &askedWeb{}, Fetch: fetch.New(nil)})
	if err != nil {
		t.Fatal(err)
	}
	for _, via := range []string{"server", "browser"} {
		if _, err := box.Call(t.Context(), toolbox.Caller{Kind: "owner"}, "http_fetch", json.RawMessage(`{"url":"https://shop.example.com/","via":"`+via+`"}`)); !errors.Is(err, agenttools.ErrDenied) {
			t.Errorf("%s: %v", via, err)
		}
	}
}

func TestHTTPFetchInASeparateSession(t *testing.T) {
	t.Parallel()
	web := &askedWeb{}
	box, err := toolbox.Default(toolbox.Deps{Fetch: publicFetch(), Web: web})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(args string) (toolbox.Result, error) {
		return box.Call(t.Context(), toolbox.Caller{Kind: "owner"}, "http_fetch", json.RawMessage(`{"url":"https://shop.example.com/",`+args+`}`))
	}
	res, err := ask(`"via":"browser","session":"work","keep":"90"`)
	if err != nil || !strings.Contains(res.Text, `"session":"work"`) || web.asked[0].Session != (agenttools.Session{Name: "work", Keep: 90}) {
		t.Fatalf("%v %s %+v", err, res.Text, web.asked)
	}
	if res, err = ask(`"via":"browser"`); err != nil || strings.Contains(res.Text, `"session"`) || web.asked[1].Session != (agenttools.Session{}) {
		t.Fatalf("%v %s %+v", err, res.Text, web.asked)
	}
	for _, args := range []string{`"session":"work"`, `"via":"browser","session":"display_0"`, `"via":"browser","keep":"run"`, `"via":"browser","session":"work","keep":"0"`} {
		if _, err := ask(args); err == nil || len(web.asked) != 2 {
			t.Errorf("%s went out: %v", args, err)
		}
	}
}
