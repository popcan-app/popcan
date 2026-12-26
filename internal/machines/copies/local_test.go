package copies

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestTheWayOnThisServer(t *testing.T) {
	t.Parallel()
	d := NewDoor(func(string) (int64, error) { return 1 << 40, nil }, slog.New(slog.DiscardHandler))
	l := NewLocal()
	over := make(chan error, 1)
	go func() { over <- d.Serve(l) }()
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, address string) (net.Conn, error) { return l.Dial(ctx, address) }}}
	defer hc.CloseIdleConnections()
	for from, want := range map[netip.Addr]int{Here: http.StatusOK, netip.MustParseAddr("10.77.0.2"): http.StatusForbidden} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := d.Open(from, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://backups/"+r.ID()+"/config", nil)
		res, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if r.Close(); res.StatusCode != want {
			t.Errorf("%s: %d, want %d", from, res.StatusCode, want)
		}
	}
	_ = l.Close()
	if err := <-over; !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
	if _, err := l.Dial(t.Context(), ""); !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
}
