package fleet

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

func served(ctx context.Context, m *Manager) func() {
	ctx, cancel := context.WithCancel(ctx)
	m.tick = 5 * time.Millisecond
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	return func() { cancel(); <-done }
}

func TestAnUpdateWhoseDownloadIsCutOffGoesOnAtTheNextServer(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, next := renewEnv(t)
	m.orders = filepath.Join(t.TempDir(), "order")
	end := served(ctx, m)
	asked, die := context.WithCancel(ctx)
	done := updating(asked, m)
	until(t, m, "downloading", renewing)
	end()
	die()
	<-done
	for range 2 {
		again := New(Options{Provider: p, Queries: m.q, Orders: m.orders})
		end = served(ctx, again)
		until(t, again, "downloading again", renewing)
		end()
		_ = again.Close()
	}
	last := New(Options{Provider: p, Queries: m.q, Orders: m.orders})
	defer last.Close()
	defer served(ctx, last)()
	until(t, last, "downloading again", renewing)
	if err := last.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if d := until(t, last, "off", func(d Device) bool { return d.State == devices.Stopped }); !renewing(d) {
		t.Fatalf("Stop ended the download: %+v", d)
	}
	next <- nil
	d := until(t, last, "updated", func(d Device) bool { return d.ImageID == newer && d.Work == nil && last.ordered() == 0 })
	if d.State != devices.Stopped || d.Desired != desiredStopped {
		t.Fatalf("%+v", d)
	}
}

func TestAnUpdateThatIsCutOffAgainAndAgainIsLeftAlone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, _, _ := renewEnv(t)
	m.orders = filepath.Join(t.TempDir(), "order")
	m.order(orderTries)
	m.owed.Store(m.ordered())
	m.resumed.Store(true)
	m.goOn(ctx)
	if m.ordered() != 0 || m.ordering.Load() {
		t.Fatal("taken up once more")
	}
	if d, err := m.Get(ctx); err != nil || d.Download != nil || d.ImageID != fake.DefaultImageID {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestAnUpdateThatFailedIsNoOrderAnyMore(t *testing.T) {
	t.Parallel()
	m, _, next := renewEnv(t)
	m.orders = filepath.Join(t.TempDir(), "order")
	done := updating(t.Context(), m)
	next <- devices.ErrDiskFull
	if r := <-done; r.err == nil || m.ordered() != 0 {
		t.Fatalf("%v, order %d", r.err, m.ordered())
	}
}
