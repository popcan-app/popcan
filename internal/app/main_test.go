package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/popcan-app/popcan/internal/capacity"
)

var errOutside = errors.New("tests stay on loopback")

func loopbackOnly(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, errOutside
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

func TestMain(m *testing.M) {
	hostProbe = capacity.Fixed{CPUs: capacity.Unknown + 1}
	scheduledUpkeep = false
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		t.DialContext, t.Proxy = loopbackOnly, nil
	}
	os.Exit(m.Run())
}

func TestTestsStayOnLoopback(t *testing.T) {
	for _, s := range blocklistSources {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = res.Body.Close()
		}
		if !errors.Is(err, errOutside) {
			t.Fatalf("%s: %v", s.ID, err)
		}
	}
}
