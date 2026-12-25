package fleet

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

type fetching struct {
	*fake.Provider
	mu    sync.Mutex
	has   bool
	tries int
	next  chan error
}

func (p *fetching) HasImage(context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.has, nil
}

func (p *fetching) FetchImage(ctx context.Context, said func(devices.Fetched)) error {
	p.mu.Lock()
	p.tries++
	p.mu.Unlock()
	said(devices.Fetched{Bytes: 5, Total: 20})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-p.next:
		p.mu.Lock()
		p.has = err == nil
		p.mu.Unlock()
		return err
	}
}

func (p *fetching) tried() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tries
}

func downloadEnv(t *testing.T) (*Manager, *fetching) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := &fetching{Provider: fake.New(time.Now), next: make(chan error)}
	t.Cleanup(func() { _ = p.Close() })
	m := New(Options{Provider: p, Queries: st.Q})
	m.tick = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done; _ = m.Close() })
	return m, p
}

func until(t *testing.T, m *Manager, what string, ok func(Device) bool) Device {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		d, err := m.Get(t.Context())
		if err == nil && ok(d) {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("not %s: %+v %+v %v", what, d, d.Download, err)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestTheFirstStartDownloadsWithoutThePage(t *testing.T) {
	t.Parallel()
	m, p := downloadEnv(t)
	ctx, page := context.WithCancel(t.Context())
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	page()
	d := until(t, m, "downloading", func(d Device) bool { return d.Download != nil && d.Download.Bytes == 5 })
	if d.Desired != desiredRunning || d.Download.State != Downloading || d.Download.Total != 20 || d.Download.Since == 0 {
		t.Fatalf("%+v %+v", d, d.Download)
	}
	if f, err := m.Fault(t.Context()); err != nil || f.Code != "" {
		t.Fatalf("a download is no fault: %+v %v", f, err)
	}
	if err := m.Start(t.Context()); err != nil {
		t.Fatal("a second start waits or fails:", err)
	}
	if err := m.Restart(t.Context()); !errors.Is(err, devices.ErrState) {
		t.Fatal(err)
	}
	p.next <- nil
	d = until(t, m, "running", func(d Device) bool { return d.State == devices.Running })
	if d.Download != nil || p.tried() != 1 {
		t.Fatalf("%+v after %d tries", d.Download, p.tried())
	}
}

func TestAFailedDownloadSaysWhyAndIsTriedAgain(t *testing.T) {
	t.Parallel()
	for code, tc := range map[string]struct {
		err   error
		fault string
	}{"failed": {devices.ErrDownload, "download"}, "space": {devices.ErrDiskFull, "space"}} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			m, p := downloadEnv(t)
			if err := m.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			p.next <- tc.err
			d := until(t, m, "failed", func(d Device) bool { return d.Download != nil && d.Download.State == DownloadFailed })
			if d.Download.Code != code || d.Download.Bytes != 5 || d.Download.FailedAt == 0 || d.Download.NextTry <= d.Download.FailedAt || d.Desired != desiredRunning {
				t.Fatalf("%+v", d.Download)
			}
			if f, err := m.Fault(t.Context()); err != nil || f.Code != tc.fault || f.Say() == "" {
				t.Fatalf("%+v %v", f, err)
			}
			time.Sleep(50 * time.Millisecond)
			if p.tried() != 1 {
				t.Fatal("tried again at once")
			}
			if err := m.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			p.next <- nil
			until(t, m, "running", func(d Device) bool { return d.State == devices.Running })
		})
	}
}

func TestTurningOffEndsTheDownload(t *testing.T) {
	t.Parallel()
	m, p := downloadEnv(t)
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	until(t, m, "downloading", func(d Device) bool { return d.Download != nil })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if d := until(t, m, "off", func(d Device) bool { return d.Desired == desiredStopped }); d.Download != nil || p.tried() != 1 {
		t.Fatalf("%+v after %d tries", d.Download, p.tried())
	}
}

type hostless struct{ *fake.Provider }

func (hostless) Create(context.Context, devices.Spec) (devices.Device, error) {
	return devices.Device{}, devices.ErrHost
}

func TestAHostThatCannotRunAPhoneStaysTheReason(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := hostless{fake.New(time.Now)}
	t.Cleanup(func() { _ = p.Close() })
	m := New(Options{Provider: p, Queries: st.Q})
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Start(t.Context()); !errors.Is(err, devices.ErrHost) {
		t.Fatal(err)
	}
	if f, err := m.Fault(t.Context()); err != nil || f.Code != "host" {
		t.Fatalf("%+v %v", f, err)
	}
}
