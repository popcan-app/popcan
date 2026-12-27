package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

type homeNet struct {
	says  map[string]string
	asked atomic.Int32
}

func (h *homeNet) RoundTrip(r *http.Request) (*http.Response, error) {
	h.asked.Add(1)
	said, ok := h.says[r.URL.Host]
	if !ok {
		return nil, errors.New("nobody there")
	}
	res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(said)), Request: r}
	if at, moves := strings.CutPrefix(said, "to "); moves {
		res.StatusCode = http.StatusFound
		res.Header.Set("Location", at)
	}
	return res, nil
}

func TestAMainServerIsFoundInTheHomeNetwork(t *testing.T) {
	t.Parallel()
	const main = `{"state":"main"}`
	h := &homeNet{says: map[string]string{
		"192.168.1.77:8080": main,
		"192.168.7.9:8080":  main,
		"192.168.1.20:8080": main,
		"192.168.1.30:8080": `{"state":"main","code":"restored"}`,
		"192.168.1.31:8080": `{"state":"replaced"}`,
		"192.168.1.32:8080": `<html>a router</html>`,
		"192.168.1.33:8080": "to http://192.168.1.77:8080/api/v1/main-server/aside",
	}}
	look := mainsAround(&http.Client{Transport: h}, func() string { return "http://192.168.7.5:8080" })
	got := look(t.Context(), []string{"http://192.168.1.20:8080", "https://panel.example.com"})
	if !slices.Equal(got, []string{"http://192.168.1.77:8080", "http://192.168.7.9:8080"}) {
		t.Errorf("%q", got)
	}
	if n := h.asked.Load(); n != 2*254-2 {
		t.Errorf("%d were asked", n)
	}
	h.asked.Store(0)
	for _, known := range [][]string{nil, {"https://panel.example.com"}, {"https://192.168.1.20"}, {"http://203.0.113.9:8080"}, {"http://[fd00::1]:8080"}} {
		if got := look(t.Context(), known); len(got) != 0 || h.asked.Load() != 0 {
			t.Errorf("%q: %q after %d", known, got, h.asked.Load())
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	_ = look(ctx, []string{"http://192.168.1.20:8080"})
}
