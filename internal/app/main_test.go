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

// withPhone lets the integration tests reach the sidecar of a phone, which has an address of Docker's.
var withPhone = os.Getenv("POPCAN_IT_SIDECAR_IMAGE") != ""

func loopbackOnly(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(host)
	if near := host == "localhost" || ip.IsLoopback() || withPhone && ip.IsPrivate(); !near {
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
	t.Parallel()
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
