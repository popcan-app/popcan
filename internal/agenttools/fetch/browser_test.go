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
