package fetch_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

func server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Set-Cookie", "s=1")
			_, _ = io.WriteString(w, "hello "+r.Header.Get("X-Test")+r.Header.Get("Cookie"))
		case "/big":
			_, _ = io.WriteString(w, strings.Repeat("a", 5000))
		case "/bin":
			_, _ = w.Write([]byte{0xff, 0xfe, 0x00})
		case "/redirect-out":
			http.Redirect(w, r, "http://forbidden.example/", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/hop":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/baltic":
			w.Header().Set("Content-Type", "text/html; charset=windows-1257")
			_, _ = w.Write([]byte("Serveri\xf8 spinta"))
		case "/cut":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, strings.Repeat("a", 999)+"ų")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch(t *testing.T) {
	srv := server(t)
	base := Policy(true)
	cases := []struct {
		name   string
		policy fetch.Policy
		req    fetch.Request
		want   string
		err    error
	}{
		{"ok", base, fetch.Request{URL: srv.URL + "/ok", Headers: map[string]string{"X-Test": "1", "Cookie": "leak", "Host": "evil.example"}}, "hello 1", nil},
		{"private by default", Policy(false), fetch.Request{URL: srv.URL + "/ok"}, "", agenttools.ErrDenied},
		{"host not allowed", fetch.Policy{Allow: []string{"api.example.com"}, AllowPrivate: true}, fetch.Request{URL: srv.URL + "/ok"}, "", agenttools.ErrDenied},
		{"deny wins", fetch.Policy{Allow: []string{"*"}, Deny: []string{"127.0.0.1"}, AllowPrivate: true}, fetch.Request{URL: srv.URL + "/ok"}, "", agenttools.ErrDenied},
		{"empty allow", fetch.Policy{AllowPrivate: true}, fetch.Request{URL: srv.URL + "/ok"}, "", agenttools.ErrDenied},
		{"https only", fetch.Policy{Allow: []string{"*"}, AllowPrivate: true, HTTPSOnly: true}, fetch.Request{URL: srv.URL + "/ok"}, "", agenttools.ErrDenied},
		{"scheme", base, fetch.Request{URL: "file:///etc/passwd"}, "", agenttools.ErrDenied},
		{"userinfo", base, fetch.Request{URL: strings.Replace(srv.URL, "http://", "http://u:p@", 1) + "/ok"}, "", agenttools.ErrDenied},
		{"redirect re-checked", fetch.Policy{Allow: []string{"127.0.0.1"}, AllowPrivate: true}, fetch.Request{URL: srv.URL + "/redirect-out"}, "", agenttools.ErrDenied},
		{"redirect loop", base, fetch.Request{URL: srv.URL + "/loop"}, "", agenttools.ErrTooLarge},
		{"redirect followed by default", base, fetch.Request{URL: srv.URL + "/hop", Headers: map[string]string{"X-Test": "2"}}, "hello 2", nil},
		{"charset decoded", base, fetch.Request{URL: srv.URL + "/baltic"}, "Serverių spinta", nil},
		{"cut rune dropped", base, fetch.Request{URL: srv.URL + "/cut"}, strings.Repeat("a", 999), nil},
		{"method", base, fetch.Request{Method: "CONNECT", URL: srv.URL}, "", agenttools.ErrInvalid},
		{"big body", base, fetch.Request{Method: "POST", URL: srv.URL + "/ok", Body: strings.Repeat("a", 2<<20)}, "", agenttools.ErrTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cl := fetch.New(func(context.Context) fetch.Policy { return c.policy })
			res, err := cl.Do(t.Context(), c.req)
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.Body != c.want || res.Headers["Set-Cookie"] != "" {
				t.Fatalf("res %+v", res)
			}
		})
	}
}

func TestErrorsSayWhy(t *testing.T) {
	srv := server(t)
	cases := []struct {
		policy fetch.Policy
		url    string
		want   string
	}{
		{Policy(false), srv.URL + "/ok", "resolves to a private"},
		{fetch.Policy{Allow: []string{"api.example.com"}, AllowPrivate: true, Lists: "Agent settings"}, srv.URL + "/ok", "127.0.0.1 is not in the allowed hosts of Agent settings"},
		{fetch.Policy{Allow: []string{"*"}, Deny: []string{"*.example", "127.0.0.1"}, AllowPrivate: true}, srv.URL + "/ok", `matches "127.0.0.1" in the blocked hosts`},
		{fetch.Policy{AllowPrivate: true}, srv.URL + "/ok", "no host is allowed"},
		{fetch.Policy{Allow: []string{"*"}, HTTPSOnly: true}, srv.URL + "/ok", "try https://127.0.0.1"},
		{fetch.Policy{Allow: []string{"127.0.0.1"}, AllowPrivate: true}, srv.URL + "/redirect-out", "redirected to forbidden.example: agenttools: denied by policy: forbidden.example is not in the allowed hosts"},
		{Policy(true), srv.URL + "/loop", "stopped after 5 redirects"},
	}
	for _, c := range cases {
		_, err := fetch.New(func(context.Context) fetch.Policy { return c.policy }).Do(t.Context(), fetch.Request{URL: c.url})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.url, err)
		}
		if c.want == "resolves to a private" && strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("the refusal names the internal address: %v", err)
		}
	}
}

func TestConnectionRefused(t *testing.T) {
	srv := server(t)
	addr := srv.URL
	srv.Close()
	_, err := fetch.New(func(context.Context) fetch.Policy { return Policy(true) }).Do(t.Context(), fetch.Request{URL: addr})
	if !errors.Is(err, agenttools.ErrUnavailable) || !strings.Contains(err.Error(), "127.0.0.1 refused the connection") {
		t.Fatal(err)
	}
}

func Policy(private bool) fetch.Policy {
	return fetch.Policy{Allow: []string{"127.0.0.1"}, AllowPrivate: private, MaxBytes: 1000}
}

func TestLimitsAndBinary(t *testing.T) {
	srv := server(t)
	cl := fetch.New(func(context.Context) fetch.Policy { return Policy(true) })
	res, err := cl.Do(t.Context(), fetch.Request{URL: srv.URL + "/big"})
	if err != nil || !res.Truncated || len(res.Body) != 1000 {
		t.Fatalf("%v %d", err, len(res.Body))
	}
	res, err = cl.Do(t.Context(), fetch.Request{URL: srv.URL + "/bin"})
	if err != nil || res.Encoding != "base64" {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestHostAllowed(t *testing.T) {
	p := fetch.Policy{Allow: []string{"api.example.com", "*.cdn.example"}, Deny: []string{"bad.cdn.example"}}
	for in, want := range map[string]bool{
		"api.example.com": true, "API.example.com.": true, "x.cdn.example": true, "cdn.example": false,
		"bad.cdn.example": false, "evil-api.example.com": false, "api.example.com.evil.example": false, "": false,
		"..": false, "x..cdn.example": false, ".cdn.example": false, "x.cdn.example..": false,
	} {
		if fetch.HostAllowed(p, in) != want {
			t.Errorf("%q", in)
		}
	}
}

func FuzzHostAllowed(f *testing.F) {
	f.Add("*.example.com", "a.example.com")
	f.Add("*", "..")
	f.Fuzz(func(t *testing.T, pat, host string) {
		if fetch.HostAllowed(fetch.Policy{Allow: []string{pat}, Deny: []string{host}}, host) {
			t.Fatal("deny lost")
		}
	})
}

func TestBlockedHostsWrapErrBlocked(t *testing.T) {
	p := fetch.Policy{Allow: []string{"allowed.example"}, Deny: []string{"*.blocked.example"}, DenyLists: "Agent settings", AllowPrivate: true}
	if got := fetch.Blocked(p, "A.BLOCKED.EXAMPLE."); !strings.Contains(got, "blocked hosts of Agent settings") {
		t.Fatalf("Blocked=%q", got)
	}
	if got := fetch.Blocked(p, "other.example"); got != "" {
		t.Fatalf("absent from Allow reported blocked: %q", got)
	}
	srv := server(t)
	deny := fetch.Policy{Allow: []string{"*"}, Deny: []string{"127.0.0.1"}, AllowPrivate: true}
	if _, err := fetch.New(func(context.Context) fetch.Policy { return deny }).Do(t.Context(), fetch.Request{URL: srv.URL + "/ok"}); !errors.Is(err, fetch.ErrBlocked) || !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("server deny err=%v", err)
	}
	absent := fetch.Policy{Allow: []string{"other.example"}, AllowPrivate: true}
	if _, err := fetch.New(func(context.Context) fetch.Policy { return absent }).Do(t.Context(), fetch.Request{URL: srv.URL + "/ok"}); !errors.Is(err, agenttools.ErrDenied) || errors.Is(err, fetch.ErrBlocked) {
		t.Fatalf("server absent err=%v", err)
	}
	if _, err := fetch.ViaBrowser(t.Context(), p, &browser{}, fetch.Request{URL: "https://a.blocked.example/"}); !errors.Is(err, fetch.ErrBlocked) || !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("browser deny err=%v", err)
	}
	if _, err := fetch.ViaBrowser(t.Context(), p, &browser{}, fetch.Request{URL: "https://other.example/"}); !errors.Is(err, agenttools.ErrDenied) || errors.Is(err, fetch.ErrBlocked) {
		t.Fatalf("browser absent err=%v", err)
	}
}
