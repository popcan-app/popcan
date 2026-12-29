package fetch_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

type browser struct {
	asked []fetch.BrowserRequest
	at    string
}

func (b *browser) Fetch(_ context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	b.asked = append(b.asked, req)
	at := b.at
	if at == "" {
		at = req.URL
	}
	return fetch.Response{Status: 200, URL: at}, nil
}

func TestTheBrowserIsAskedOnlyForPublicSites(t *testing.T) {
	all := fetch.Policy{Allow: []string{"*"}, Deny: []string{"*.evil.example"}, AllowPrivate: true}
	for _, u := range []string{
		"http://shop.example/", "ftp://shop.example/", "https://127.0.0.1/", "https://127.0.0.1./", "https://127.1/", "https://2130706433/", "https://0x7f000001/",
		"https://0x7f.0.0.0x1/", "https://10.0.0.1/", "https://8.8.8.8/", "https://[::1]/", "https://[fd00::1]:8443/", "https://localhost/", "https://a.localhost/", "https://router/",
		"https://nas.local/", "https://box.lan/", "https://x.home.arpa/", "https://metadata.google.internal/", "https://a.evil.example/", "https://user:pw@127.0.0.1/", "https:///x",
	} {
		b := &browser{}
		if _, err := fetch.ViaBrowser(t.Context(), all, b, fetch.Request{URL: u}); !errors.Is(err, agenttools.ErrDenied) || len(b.asked) != 0 {
			t.Errorf("%s: %v, asked %d times", u, err, len(b.asked))
		}
	}
	b := &browser{}
	if _, err := fetch.ViaBrowser(t.Context(), all, b, fetch.Request{URL: "https://shop.example/a?b=1", Method: "post", Body: "x", MaxBytes: 5 << 20}); err != nil {
		t.Fatal(err)
	}
	r := b.asked[0]
	if r.Method != http.MethodPost || string(r.Body) != "x" || r.MaxBytes != fetch.MaxBrowserAnswer || r.Timeout <= 0 || strings.Join(r.AllowHosts, " ") != "*" || strings.Join(r.DenyHosts, " ") != "*.evil.example" {
		t.Fatalf("%+v", r)
	}
}

func TestTheBrowserIsNotFollowedToARefusedHost(t *testing.T) {
	p := fetch.Policy{Allow: []string{"shop.example"}}
	for _, at := range []string{"https://evil.example/", "http://shop.example/", "https://127.0.0.1/"} {
		if _, err := fetch.ViaBrowser(t.Context(), p, &browser{at: at}, fetch.Request{URL: "https://shop.example/"}); !errors.Is(err, agenttools.ErrDenied) {
			t.Errorf("%s: %v", at, err)
		}
	}
}

type failingBrowser struct{ err error }

func (b failingBrowser) Fetch(context.Context, fetch.BrowserRequest) (fetch.Response, error) {
	return fetch.Response{}, b.err
}

func TestWithBrowserSitesIntersectsAllowAndExplainsRedirectDenial(t *testing.T) {
	cases := []struct {
		name  string
		allow []string
		sites []string
		url   string
		want  []string
		deny  bool
	}{
		{"wildcard", []string{"*"}, []string{"shop.example"}, "", []string{"shop.example", "*.shop.example"}, false},
		{"subdomain allow", []string{"a.shop.example"}, []string{"shop.example"}, "", []string{"a.shop.example"}, false},
		{"parent wildcard", []string{"*.example"}, []string{"shop.example"}, "", []string{"shop.example", "*.shop.example"}, false},
		{"same wildcard", []string{"*.shop.example"}, []string{"shop.example"}, "", []string{"*.shop.example"}, false},
		{"deeper wildcard", []string{"*.a.shop.example"}, []string{"shop.example"}, "https://b.a.shop.example/", []string{"*.a.shop.example"}, false},
		{"other host", []string{"other.example"}, []string{"shop.example"}, "", nil, true},
		{"multiple sites", []string{"*"}, []string{"shop.example", "cdn.example"}, "", []string{"shop.example", "*.shop.example", "cdn.example", "*.cdn.example"}, false},
		{"empty sites", []string{"*"}, nil, "", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &browser{}
			u := tc.url
			if u == "" {
				u = "https://a.shop.example/"
			}
			ctx := fetch.WithBrowserSites(t.Context(), tc.sites)
			_, err := fetch.ViaBrowser(ctx, fetch.Policy{Allow: tc.allow}, b, fetch.Request{URL: u})
			if tc.deny {
				if !errors.Is(err, agenttools.ErrDenied) || len(b.asked) != 0 {
					t.Fatalf("got err=%v asked=%d", err, len(b.asked))
				}
				return
			}
			if err != nil || len(b.asked) != 1 || strings.Join(b.asked[0].AllowHosts, " ") != strings.Join(tc.want, " ") {
				t.Fatalf("err=%v asked=%+v want=%v", err, b.asked, tc.want)
			}
		})
	}
	ctx := fetch.WithBrowserSites(t.Context(), []string{"shop.example"})
	_, err := fetch.ViaBrowser(ctx, fetch.Policy{Allow: []string{"*"}}, failingBrowser{err: agenttools.ErrDenied}, fetch.Request{URL: "https://shop.example/"})
	if !errors.Is(err, agenttools.ErrDenied) || !strings.Contains(err.Error(), "redirected to another site that is not allowed yet for signed-in browser requests") {
		t.Fatalf("redirect err=%v", err)
	}
}

func TestTheBrowserSetsItsOwnHeaders(t *testing.T) {
	p := fetch.Policy{Allow: []string{"*"}}
	for _, h := range []string{"Cookie", "cookie", "HOST", "Origin", "referer", "User-Agent", "user-agent", "Sec-Fetch-Site", "sec-ch-ua", "bad name", ""} {
		if _, err := fetch.ViaBrowser(t.Context(), p, &browser{}, fetch.Request{URL: "https://shop.example/", Headers: map[string]string{h: "x"}}); !errors.Is(err, agenttools.ErrInvalid) {
			t.Errorf("%q: %v", h, err)
		}
	}
	if _, err := fetch.ViaBrowser(t.Context(), p, &browser{}, fetch.Request{URL: "https://shop.example/", Headers: map[string]string{"X-A": "a\r\nb: c"}}); !errors.Is(err, agenttools.ErrInvalid) {
		t.Error(err)
	}
	if _, err := fetch.ViaBrowser(t.Context(), p, &browser{}, fetch.Request{URL: "https://shop.example/", Headers: map[string]string{"Accept": "text/html", "authorization": "Bearer x"}}); err != nil {
		t.Error(err)
	}
}

func TestLimitsAndMissingParts(t *testing.T) {
	p := fetch.Policy{Allow: []string{"*"}}
	if _, err := fetch.ViaBrowser(t.Context(), p, &browser{}, fetch.Request{URL: "https://shop.example/", Method: "POST", Body: strings.Repeat("x", fetch.MaxBrowserBody+1)}); !errors.Is(err, agenttools.ErrTooLarge) {
		t.Error(err)
	}
	if _, err := fetch.ViaBrowser(t.Context(), p, nil, fetch.Request{URL: "https://shop.example/"}); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Error(err)
	}
	var none *fetch.Client
	for name, c := range map[string]*fetch.Client{"no client": none, "no policy": fetch.New(nil)} {
		if _, err := c.ViaBrowser(t.Context(), &browser{}, fetch.Request{URL: "https://shop.example/"}); !errors.Is(err, agenttools.ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := c.Do(t.Context(), fetch.Request{URL: "https://shop.example/"}); !errors.Is(err, agenttools.ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHintAndHeaderNames(t *testing.T) {
	for status, want := range map[int]bool{200: false, 401: false, 403: true, 404: false, 429: true, 500: false, 503: true} {
		if got := fetch.Hint(t.Context(), nil, status); (got != "") != want || want && !strings.Contains(got, `via "browser"`) {
			t.Errorf("%d: %q", status, got)
		}
	}
	for _, can := range []bool{true, false} {
		if got := fetch.Hint(t.Context(), knowing{can: can}, 403); (got != "") != can {
			t.Errorf("a browser that can: %v, %q", can, got)
		}
	}
	r := fetch.Answer(200, "https://shop.example/", map[string]string{"content-type": "text/html; charset=utf-8", "set-cookie": "s=1"}, []byte("<p>abc"), 4)
	if len(r.Headers) != 1 || r.Headers["Content-Type"] == "" || r.Body != "<p>a" || !r.Truncated {
		t.Fatalf("%+v", r)
	}
}

type knowing struct {
	fetch.Browser
	can bool
}

func (k knowing) CanFetch(context.Context) bool { return k.can }
