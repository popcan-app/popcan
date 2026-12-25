package fetch

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func TestASecretHeaderIsSentOnceAndNotPassedOn(t *testing.T) {
	t.Parallel()
	const value = "invented-key-value-1"
	var got []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+" "+r.Header.Get("X-Api-Key"))
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, "/next", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(func(context.Context) Policy { return Policy{Allow: []string{"127.0.0.1"}, AllowPrivate: true} })
	c.roots = x509.NewCertPool()
	c.roots.AddCert(srv.Certificate())
	ask := func(path string, s SecretHeader) (Response, error) {
		return c.Do(t.Context(), Request{URL: srv.URL + path, Secret: &s})
	}
	res, err := ask("/hop", SecretHeader{"X-Api-Key", value})
	if err != nil || res.Status != http.StatusFound || !slices.Equal(got, []string{"/hop " + value}) {
		t.Fatal(res.Status, len(got), err)
	}
	for name, s := range map[string]SecretHeader{"a cookie": {"Cookie", value}, "a line": {"X-Api-Key", value + "\r\nX-Other: 1"}, "nothing": {"X-Api-Key", ""}} {
		if _, err := ask("/ok", s); !errors.Is(err, agenttools.ErrInvalid) || strings.Contains(err.Error(), value) {
			t.Errorf("%s: %v", name, err)
		}
	}
	plain := strings.Replace(srv.URL, "https://", "http://", 1)
	if _, err := c.Do(t.Context(), Request{URL: plain, Secret: &SecretHeader{"X-Api-Key", value}}); !errors.Is(err, agenttools.ErrInvalid) {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatal("a refused request was sent")
	}
}
