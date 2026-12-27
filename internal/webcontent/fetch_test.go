package webcontent_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestFetchThroughTheBrowser(t *testing.T) {
	req := fetch.BrowserRequest{Method: "GET", URL: "https://shop.example/", AllowHosts: []string{"*"}, DenyHosts: []string{"bad.example"}, MaxBytes: 1 << 20, Timeout: time.Second}
	s, srv := setup(t, "web")
	if _, err := s.Fetch(t.Context(), "display_0", req); !errors.Is(err, agenttools.ErrUnsupported) || !strings.Contains(err.Error(), "not supported by this phone yet") {
		t.Fatal(err)
	}
	if slices.Contains(srv.Calls(), "web.fetch") {
		t.Fatal("asked a phone without the feature")
	}
	s, srv = setup(t, "web", deviceapi.FeatureWebFetch)
	srv.Handle("web.fetch", func(*deviceapitest.Call) (any, error) {
		return map[string]any{
			"status": 200, "url": "https://shop.example/", "body": "PGgxPkhpPC9oMT4=", "truncated": true,
			"headers": map[string]string{"content-type": "text/html", "SET-COOKIE": "sid=1", "x-token": "secret"},
		}, nil
	})
	got, err := s.Fetch(t.Context(), "display_0", req)
	if err != nil || got.Body != "<h1>Hi</h1>" || got.Encoding != "text" || !got.Truncated || !maps.Equal(got.Headers, map[string]string{"Content-Type": "text/html"}) {
		t.Fatalf("%+v %v", got, err)
	}
	hold := make(chan struct{})
	srv.Handle("web.fetch", func(*deviceapitest.Call) (any, error) { <-hold; return nil, nil })
	slow, end := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer end()
	if _, err := s.Fetch(slow, "display_0", req); err == nil {
		t.Fatal("answered")
	}
	close(hold)
	if _, err := s.Fetch(t.Context(), "display_0", req); err == nil {
		t.Fatal("the connection of a caller that left is used again")
	}
	s, srv = setup(t, "web", deviceapi.FeatureWebFetch)
	for code, want := range map[string]error{
		"bad_request": agenttools.ErrInvalid, "no_slot": agenttools.ErrNotFound, "host_refused": agenttools.ErrDenied, "timeout": agenttools.ErrUnavailable,
		"too_large": agenttools.ErrTooLarge, "network": agenttools.ErrUnavailable, "helper_unavailable": agenttools.ErrUnavailable,
	} {
		srv.Handle("web.fetch", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: code} })
		if _, err := s.Fetch(t.Context(), "display_0", req); !errors.Is(err, want) {
			t.Errorf("%s: %v", code, err)
		}
	}
}
