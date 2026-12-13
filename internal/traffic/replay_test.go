package traffic

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func appFlow() Flow {
	return Flow{
		Device: "d1", Package: "lt.iki.app", Work: "w1", UID: 10123, Host: "iki.lt", Dst: "203.0.113.7:443", Decrypted: true,
		Method: "GET", URL: "https://iki.lt/wp-json/iki-app/v1/orders?page=1",
		ReqHead: map[string]string{
			"Authorization": "Bearer app-token", "Cookie": "sid=1", "User-Agent": "okhttp/4", "If-None-Match": `"abc"`,
			"Content-Length": "0", "Host": "iki.lt", "Connection": "keep-alive", "Accept-Encoding": "gzip",
		},
	}
}

func TestReplayKeepsOnlyReplayableFlows(t *testing.T) {
	r := NewReplays(nil)
	cases := map[string]func(*Flow){
		"post":          func(f *Flow) { f.Method = "POST" },
		"put":           func(f *Flow) { f.Method = "PUT" },
		"not decrypted": func(f *Flow) { f.Decrypted = false },
		"no work":       func(f *Flow) { f.Work = "" },
		"plain http":    func(f *Flow) { f.URL = "http://iki.lt/x" },
		"other host":    func(f *Flow) { f.URL = "https://evil.example/x" },
		"failed":        func(f *Flow) { f.Error = "dial" },
		"no app":        func(f *Flow) { f.UID, f.Package = -1, "" },
	}
	id := uint64(1)
	for name, mut := range cases {
		f := appFlow()
		mut(&f)
		r.Keep(id, f)
		if r.Kept(f.Work, id) {
			t.Errorf("%s: kept", name)
		}
		id++
	}
	r.Keep(id, appFlow())
	if !r.Kept("w1", id) || r.Kept("w2", id) {
		t.Fatal("a GET of the work is replayable by that work only")
	}
}

func TestReplayPlan(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	r := NewReplays(func() time.Time { return now })
	r.Keep(7, appFlow())
	p, err := r.Plan("w1", 7, ReplayChange{Path: "/wp-json/iki-app/v1/orders/42"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Device != "d1" || p.Request.URL != "https://iki.lt/wp-json/iki-app/v1/orders/42?page=1" || p.Request.Dst != "203.0.113.7:443" || p.Request.UID != 10123 {
		t.Fatalf("plan %+v", p)
	}
	h := p.Request.Header
	if h["Authorization"] != "Bearer app-token" || h["Cookie"] != "sid=1" || h["User-Agent"] != "okhttp/4" || h["Accept-Encoding"] != "gzip" {
		t.Fatalf("the app's own headers are carried: %v", h)
	}
	for _, k := range []string{"If-None-Match", "Content-Length", "Host", "Connection"} {
		if _, ok := h[k]; ok {
			t.Fatalf("%s carried", k)
		}
	}
	q := ""
	p, err = r.Plan("w1", 7, ReplayChange{Query: &q})
	if err != nil || p.Request.URL != "https://iki.lt/wp-json/iki-app/v1/orders" || p.Wait != ReplayInterval {
		t.Fatalf("query cleared and spaced: %+v %v", p, err)
	}
	if _, err := r.Plan("w2", 7, ReplayChange{}); !errors.Is(err, ErrReplayNoFlow) {
		t.Fatalf("another work: %v", err)
	}
	if _, err := r.Plan("w1", 8, ReplayChange{}); !errors.Is(err, ErrReplayNoFlow) {
		t.Fatalf("unknown flow: %v", err)
	}
	now = now.Add(ReplayMaxAge + time.Second)
	if _, err := r.Plan("w1", 7, ReplayChange{}); !errors.Is(err, ErrReplayExpired) {
		t.Fatalf("stale: %v", err)
	}
}

func TestReplayTargetStaysOnTheHost(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, ch := range []ReplayChange{
		{Path: "//evil.example/x"},
		{Path: "https://evil.example/x"},
		{Path: "evil.example/x"},
		{Path: "/a/../b"},
		{Path: "/a/./b"},
		{Path: "/a?b=1"},
		{Path: "/a#f"},
		{Path: "/a b"},
		{Path: "/a\r\nHost: evil"},
		{Path: "/a\\b"},
		{Path: "/" + strings.Repeat("a", MaxReplayTarget)},
		{Query: str("a=1#f")},
		{Query: str("a=1 b")},
		{Query: str("a\n")},
	} {
		if _, err := ReplayURL("https://iki.lt/x", ch); !errors.Is(err, ErrReplayTarget) {
			t.Errorf("%+v: %v", ch, err)
		}
	}
	u, err := ReplayURL("https://iki.lt/x?y=1", ReplayChange{Path: "/orders/%2Fid", Query: str("?a=1&b=2")})
	if err != nil || u != "https://iki.lt/orders/%2Fid?a=1&b=2" {
		t.Fatalf("%q %v", u, err)
	}
}

func TestReplayCapPerWork(t *testing.T) {
	r := NewReplays(nil)
	r.Keep(1, appFlow())
	for range ReplayPerWork {
		if _, err := r.Plan("w1", 1, ReplayChange{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Plan("w1", 1, ReplayChange{}); !errors.Is(err, ErrReplayLimit) {
		t.Fatalf("cap: %v", err)
	}
}

func TestReplayForgetAndBound(t *testing.T) {
	r := NewReplays(nil)
	for i := range ReplayTemplates + 10 {
		r.Keep(uint64(i+1), appFlow())
	}
	if r.Kept("w1", 1) || !r.Kept("w1", ReplayTemplates+10) {
		t.Fatal("oldest kept requests go first")
	}
	r.Forget("d1")
	if r.Kept("w1", ReplayTemplates+10) {
		t.Fatal("forgotten with the device's flows")
	}
}

func TestReplayRequestWire(t *testing.T) {
	ok := ReplayRequest{UID: 10123, Package: "lt.iki.app", Dst: "203.0.113.7:443", Host: "iki.lt", Method: "GET", URL: "https://iki.lt/a", Header: map[string]string{"Cookie": "sid=1"}}
	b, err := EncodeReplay(ok)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeReplay(b); err != nil || got.Header["Cookie"] != "sid=1" {
		t.Fatalf("%+v %v", got, err)
	}
	for name, mut := range map[string]func(*ReplayRequest){
		"post":        func(r *ReplayRequest) { r.Method = "POST" },
		"http":        func(r *ReplayRequest) { r.URL = "http://iki.lt/a" },
		"other host":  func(r *ReplayRequest) { r.URL = "https://evil.example/a" },
		"userinfo":    func(r *ReplayRequest) { r.URL = "https://u@iki.lt/a" },
		"name dst":    func(r *ReplayRequest) { r.Dst = "iki.lt:443" },
		"crlf header": func(r *ReplayRequest) { r.Header = map[string]string{"X": "a\r\nHost: evil"} },
		"bad name":    func(r *ReplayRequest) { r.Header = map[string]string{"X Y": "a"} },
		"host header": func(r *ReplayRequest) { r.Header = map[string]string{"Host": "evil.example"} },
		"no package":  func(r *ReplayRequest) { r.Package = "" },
	} {
		r := ok
		mut(&r)
		if _, err := EncodeReplay(r); !errors.Is(err, ErrReplayRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := DecodeReplay([]byte(`{"method":"GET"`)); err == nil {
		t.Fatal("broken json")
	}
}

func FuzzReplayTarget(f *testing.F) {
	f.Add([]byte(`{"uid":1,"package":"a.b","dst":"203.0.113.7:443","host":"iki.lt","method":"GET","url":"https://iki.lt/a","header":{"Cookie":"x"}}`), "/orders/1", "page=2")
	f.Add([]byte(`{}`), "//evil.example", "a#b")
	f.Fuzz(func(t *testing.T, b []byte, path, query string) {
		if r, err := DecodeReplay(b); err == nil {
			if r.Validate() != nil || !replayable(r.Method) {
				t.Fatal("decoded an invalid request")
			}
		}
		u, err := ReplayURL("https://iki.lt/x?y=1", ReplayChange{Path: path, Query: &query})
		if err != nil {
			return
		}
		p, perr := url.Parse(u)
		if perr != nil || p.Scheme != "https" || p.Host != "iki.lt" || p.User != nil || p.Fragment != "" {
			t.Fatalf("%q left the host: %q", path, u)
		}
	})
}
