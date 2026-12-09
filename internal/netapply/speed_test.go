package netapply_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/exitspeed"
	"github.com/popcan-app/popcan/internal/netapply"
)

func TestThroughputThroughTheChosenExit(t *testing.T) {
	ctx := context.Background()
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			_, _ = w.Write(make([]byte, 1024))
		case "/up":
			_, _ = io.Copy(io.Discard, r.Body)
		default:
			_, _ = w.Write(make([]byte, 64<<10))
		}
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ex := e.exit(t)
	pool := fake.New()
	var mu sync.Mutex
	var dials []string
	pool.SetDialer(func(ctx context.Context, exit, network, addr string) (net.Conn, error) {
		mu.Lock()
		dials = append(dials, exit+" "+addr)
		mu.Unlock()
		if addr != "192.0.2.10:80" {
			return nil, errors.New("unreachable")
		}
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	})
	down, up := "http://192.0.2.10/down", "http://192.0.2.10/up"
	o := e.o
	o.Pool = pool
	o.SpeedTest = func(context.Context) (string, string) { return down, up }
	a := netapply.New(o)
	if err := a.ApplyExits(ctx); err != nil {
		t.Fatal(err)
	}

	res, err := a.Throughput(ctx, ex)
	if err != nil || res.DownloadBytes != 64<<10 || res.UploadBytes <= 0 || res.UploadBytes > exitspeed.MaxUpload || res.DownloadBps <= 0 {
		t.Fatal(res, err)
	}
	if _, err := a.Throughput(ctx, "wg-missing"); !errors.Is(err, exits.ErrUnknown) {
		t.Fatal(err)
	}

	down = "http://192.0.2.10/slow"
	done := make(chan error, 1)
	go func() { _, err := a.Throughput(ctx, ex); done <- err }()
	<-entered
	if _, err := a.Throughput(ctx, ex); !errors.Is(err, netapply.ErrBusy) {
		t.Fatal("two tests at once", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	down = "http://speed.example.com/down"
	if _, err := a.Throughput(ctx, ex); !errors.Is(err, exitspeed.ErrResolve) {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(dials, ex+" 10.64.0.1:53") {
		t.Fatal("the exit's own resolver was not asked", dials)
	}
	for _, d := range dials {
		if d[:len(ex)] != ex {
			t.Fatal("dialed outside the exit", d)
		}
	}

	pool.SetDown(ex, true)
	down = "http://192.0.2.10/down"
	if _, err := a.Throughput(ctx, ex); !errors.Is(err, exits.ErrDown) {
		t.Fatal(err)
	}
	if _, err := netapply.New(e.o).Throughput(ctx, ex); !errors.Is(err, netapply.ErrNoPool) {
		t.Fatal(err)
	}
}
