//go:build load

package e2e

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}

func TestLoad(t *testing.T) {
	c := newClient(t)
	id := c.runningDevice(t)
	seconds := envInt("POPCAN_LOAD_SECONDS", 30)
	workers := envInt("POPCAN_LOAD_WORKERS", 32)
	streams := envInt("POPCAN_LOAD_STREAMS", 4)
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(seconds)*time.Second)
	defer cancel()

	paths := []string{"/api/v1/session", "/api/v1/devices", "/api/v1/devices/" + id, "/api/v1/devices/" + id + "/displays"}
	var mu sync.Mutex
	var latencies []time.Duration
	var errs, shots atomic.Int64
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			var local []time.Duration
			for i := w; ctx.Err() == nil; i++ {
				start := time.Now()
				err := c.do(ctx, http.MethodGet, paths[i%len(paths)], nil, nil)
				if ctx.Err() != nil {
					break
				}
				if err != nil {
					errs.Add(1)
					continue
				}
				local = append(local, time.Since(start))
			}
			mu.Lock()
			latencies = append(latencies, local...)
			mu.Unlock()
		})
	}
	wg.Go(func() {
		for ctx.Err() == nil {
			var b []byte
			if err := c.do(ctx, http.MethodGet, "/api/v1/devices/"+id+"/displays/0/screenshot?format=jpeg&maxSize=720", nil, &b); err == nil {
				shots.Add(1)
			} else if ctx.Err() == nil {
				errs.Add(1)
			}
		}
	})
	frames := make([]atomic.Int64, streams)
	for s := range streams {
		wg.Go(func() {
			ws, _, err := websocket.Dial(ctx, c.wsURL("/api/v1/devices/"+id+"/displays/0/video?maxSize=720&maxFps=30"), &websocket.DialOptions{
				HTTPHeader: http.Header{"Authorization": {"Bearer " + c.token}},
			})
			if err != nil {
				errs.Add(1)
				return
			}
			defer func() { _ = ws.CloseNow() }()
			ws.SetReadLimit(16 << 20)
			for {
				typ, b, err := ws.Read(ctx)
				if err != nil {
					return
				}
				if typ == websocket.MessageBinary && len(b) > 9 {
					frames[s].Add(1)
				}
			}
		})
	}
	wg.Go(func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for i := 0; ctx.Err() == nil; i++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = c.do(ctx, http.MethodPost, "/api/v1/devices/"+id+"/displays/0/swipe", map[string]any{"x1": 540, "y1": 1800 - (i%2)*1000, "x2": 540, "y2": 800 + (i%2)*1000, "ms": 200}, nil)
			}
		}
	})
	wg.Wait()

	slices.Sort(latencies)
	n := len(latencies)
	if n == 0 {
		t.Fatalf("no API request succeeded (%d errors)", errs.Load())
	}
	pct := func(p float64) time.Duration { return latencies[min(n-1, int(float64(n)*p))] }
	rps := float64(n) / float64(seconds)
	t.Logf("API: %d requests in %d s (%.0f/s) by %d workers, p50 %s, p95 %s, p99 %s, max %s; %d errors; %d screenshots",
		n, seconds, rps, workers, pct(0.50), pct(0.95), pct(0.99), latencies[n-1], errs.Load(), shots.Load())
	for s := range frames {
		t.Logf("stream %d: %d frames (%.1f/s)", s, frames[s].Load(), float64(frames[s].Load())/float64(seconds))
		if frames[s].Load() == 0 {
			t.Errorf("stream %d received no frame", s)
		}
	}
	if float64(errs.Load()) > 0.01*float64(n) {
		t.Errorf("%d errors for %d requests", errs.Load(), n)
	}
	if pct(0.99) > time.Second {
		t.Errorf("API p99 %s over 1 s", pct(0.99))
	}
}
