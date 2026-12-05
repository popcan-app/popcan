package fetch_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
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
		{"redirect loop", base, fetch.Request{URL: srv.URL + "/loop"}, "", agenttools.ErrDenied},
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

func TestPrivateAddr(t *testing.T) {
	for in, want := range map[string]bool{
		"127.0.0.1": true, "10.1.2.3": true, "172.16.0.1": true, "192.168.1.1": true, "169.254.169.254": true,
		"100.64.0.1": true, "0.0.0.0": true, "::1": true, "fd00::1": true, "fe80::1": true, "::ffff:127.0.0.1": true,
		"93.184.215.14": false, "2606:2800:21f:cb07:6820:80da:af6b:8b2c": false,
	} {
		if fetch.PrivateAddr(netip.MustParseAddr(in)) != want {
			t.Errorf("%s", in)
		}
	}
}

func TestHostAllowed(t *testing.T) {
	p := fetch.Policy{Allow: []string{"api.example.com", "*.cdn.example"}, Deny: []string{"bad.cdn.example"}}
	for in, want := range map[string]bool{
		"api.example.com": true, "API.example.com.": true, "x.cdn.example": true, "cdn.example": false,
		"bad.cdn.example": false, "evil-api.example.com": false, "api.example.com.evil.example": false, "": false,
	} {
		if fetch.HostAllowed(p, in) != want {
			t.Errorf("%q", in)
		}
	}
}

func FuzzHostAllowed(f *testing.F) {
	f.Add("*.example.com", "a.example.com")
	f.Fuzz(func(t *testing.T, pat, host string) {
		if fetch.HostAllowed(fetch.Policy{Allow: []string{pat}, Deny: []string{host}}, host) {
			t.Fatal("deny lost")
		}
	})
}
