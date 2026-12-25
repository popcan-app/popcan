package reach

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api"
)

type visit struct {
	port   string
	host   string
	header map[string]string
	plain  bool
	silent bool
}

func checked(t *testing.T, kind, address string, trusted bool, v *visit) Result {
	t.Helper()
	s := New(func(context.Context, string) string { return address }, time.Now)
	id, at, err := s.Start(t.Context(), kind)
	if err != nil {
		t.Fatal(err)
	}
	if v != nil {
		h := s.PagesHandler(http.NotFoundHandler())
		if v.port == Panel {
			h = s.Door(Panel, http.NotFoundHandler())
		}
		srv := httptest.NewServer(api.Forwarded(func(context.Context, netip.Addr) bool { return trusted }, func(context.Context) string { return address }, h))
		defer srv.Close()
		reachIt(t, srv, at, v)
	}
	r, err := s.Result(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func reachIt(t *testing.T, srv *httptest.Server, at string, v *visit) {
	t.Helper()
	_, rest, _ := strings.Cut(at, "://")
	_, path, _ := strings.Cut(rest, "/")
	h := http.Header{}
	for k, x := range v.header {
		h.Set(k, x)
	}
	if v.plain {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/"+path, nil)
		req.Host, req.Header = v.host, h
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatal(res.StatusCode)
		}
		return
	}
	ws, res, err := websocket.Dial(t.Context(), srv.URL+"/"+path, &websocket.DialOptions{HTTPHeader: h, Host: v.host})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	defer func() { _ = ws.CloseNow() }()
	if v.silent {
		return
	}
	if err := ws.Write(t.Context(), websocket.MessageText, []byte("popcan")); err != nil {
		t.Fatal(err)
	}
	if _, b, err := ws.Read(t.Context()); err != nil || string(b) != "ok" {
		t.Fatal(string(b), err)
	}
}

func TestACheckNamesWhatToMend(t *testing.T) {
	t.Parallel()
	const panel, pages = "https://panel.example", "https://pages.example:8443/"
	named := map[string]string{"X-Forwarded-For": "198.51.100.1", "X-Forwarded-Proto": "https"}
	for name, tt := range map[string]struct {
		kind, address string
		trusted       bool
		visit         *visit
		want          []string
		host          string
	}{
		"all well":               {kind: Panel, address: panel, trusted: true, visit: &visit{port: Panel, host: "panel.example", header: named}},
		"pages all well":         {kind: Pages, address: pages, trusted: true, visit: &visit{port: Pages, host: "Pages.example:8443", header: named}},
		"nothing arrives":        {kind: Panel, address: panel, want: []string{Unreachable}},
		"nothing without TLS":    {kind: Panel, address: "http://panel.example", want: []string{Unreachable, NoTLS}},
		"pages show the panel":   {kind: Pages, address: pages, trusted: true, visit: &visit{port: Panel, host: "pages.example:8443", header: named}, want: []string{OtherPort}},
		"the panel shows pages":  {kind: Panel, address: panel, trusted: true, visit: &visit{port: Pages, host: "panel.example", header: named}, want: []string{OtherPort}},
		"the host is changed":    {kind: Panel, address: panel, trusted: true, visit: &visit{port: Panel, host: "127.0.0.1:8080", header: named}, want: []string{OtherHost}, host: "127.0.0.1:8080"},
		"no live connection":     {kind: Panel, address: panel, trusted: true, visit: &visit{port: Panel, host: "panel.example", header: named, plain: true}, want: []string{NoLive}},
		"nothing said":           {kind: Panel, address: panel, trusted: true, visit: &visit{port: Panel, host: "panel.example", header: named, silent: true}, want: []string{NoLive}},
		"an unknown proxy":       {kind: Panel, address: panel, visit: &visit{port: Panel, host: "panel.example", header: named}, want: []string{ProxyUnset}},
		"a silent proxy":         {kind: Panel, address: panel, visit: &visit{port: Panel, host: "panel.example"}, want: []string{ProxySilent}},
		"a trusted silent one":   {kind: Panel, address: panel, trusted: true, visit: &visit{port: Panel, host: "panel.example", header: map[string]string{"X-Forwarded-Proto": "https"}}, want: []string{ProxySilent}},
		"a visitor unknown":      {kind: Panel, address: panel, trusted: true, visit: &visit{port: Panel, host: "panel.example", header: map[string]string{"X-Forwarded-For": "unknown"}}, want: []string{ProxySilent}},
		"pages of this computer": {kind: Pages, address: "http://pages.localhost:8081", visit: &visit{port: Pages, host: "pages.localhost:8081"}, want: []string{}},
		"no TLS":                 {kind: Panel, address: "http://panel.example:8080", visit: &visit{port: Panel, host: "panel.example:8080"}, want: []string{NoTLS}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := checked(t, tt.kind, tt.address, tt.trusted, tt.visit)
			if r.Problems == nil || !slices.Equal(r.Problems, tt.want) || r.Host != tt.host {
				t.Fatalf("%+v", r)
			}
			if asks := slices.Contains(tt.want, ProxyUnset) || slices.Contains(tt.want, ProxySilent); asks != (r.Proxy != "") {
				t.Fatalf("proxy %q", r.Proxy)
			}
		})
	}
}

func TestStrangersLearnNothingFromTheCheck(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	s := New(func(context.Context, string) string { return "https://panel.example" }, func() time.Time { return now })
	id, _, err := s.Start(t.Context(), Panel)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(method, target string) int {
		w := httptest.NewRecorder()
		s.Door(Panel, http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), method, target, nil))
		return w.Code
	}
	for _, target := range []string{CheckPath, CheckPath + "?ticket=", CheckPath + "?ticket=chk_aaaaaaaaaaaaaaaa", CheckPath + "/?ticket=" + id, "/?ticket=" + id} {
		if code := ask(http.MethodGet, target); code != http.StatusNotFound {
			t.Errorf("%s: %d", target, code)
		}
	}
	if code := ask(http.MethodPost, CheckPath+"?ticket="+id); code != http.StatusNotFound {
		t.Errorf("a POST: %d", code)
	}
	if r, _ := s.Result(t.Context(), id); !slices.Equal(r.Problems, []string{Unreachable}) {
		t.Errorf("a stranger's guess counted: %v", r.Problems)
	}
	now = now.Add(ticketLife)
	if code := ask(http.MethodGet, CheckPath+"?ticket="+id); code != http.StatusNotFound {
		t.Errorf("an old ticket: %d", code)
	}
	if _, err := s.Result(t.Context(), id); err == nil {
		t.Error("an old check has a result")
	}
}

func TestTicketsAreFew(t *testing.T) {
	t.Parallel()
	s := New(func(context.Context, string) string { return "https://panel.example" }, time.Now)
	first, _, _ := s.Start(t.Context(), Panel)
	for range maxTickets {
		if _, _, err := s.Start(t.Context(), Panel); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.tickets) != maxTickets {
		t.Fatal(len(s.tickets))
	}
	if _, err := s.Result(t.Context(), first); err == nil {
		t.Fatal("the oldest stayed")
	}
	s.address = func(context.Context, string) string { return "" }
	if _, _, err := s.Start(t.Context(), Panel); err == nil {
		t.Fatal("a check of no address")
	}
}

func TestAHostNameIsShownPlainly(t *testing.T) {
	t.Parallel()
	if got := printable("a\u202eb\n" + strings.Repeat("x", 400)); strings.ContainsAny(got, "\n\u202e") || len(got) > 259 {
		t.Fatalf("%q", got)
	}
	b, err := json.Marshal(Result{Problems: []string{}})
	if err != nil || string(b) != `{"problems":[]}` {
		t.Fatal(string(b), err)
	}
}
