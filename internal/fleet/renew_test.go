package fleet

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

const newer = "sha256:fake0002"

type update struct {
	u   ImageUpdate
	err error
}

// renewEnv is a phone with a newer image whose download ends with what is sent to next.
func renewEnv(t *testing.T) (*Manager, *fake.Provider, chan error) {
	t.Helper()
	m, p, _ := clocked(t)
	next := make(chan error)
	p.OnPullImage(func(ctx context.Context, said func(devices.Fetched)) error {
		said(devices.Fetched{})
		said(devices.Fetched{Bytes: 5, Total: 20, Unpacking: true})
		select {
		case <-ctx.Done():
			return devices.ErrDownload
		case err := <-next:
			return err
		}
	})
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.PublishImage(fake.DefaultImage, newer, true)
	m.renewWait = time.Millisecond
	return m, p, next
}

func updating(ctx context.Context, m *Manager) chan update {
	done := make(chan update, 1)
	go func() {
		u, err := m.UpdateImage(ctx, 5*time.Second)
		done <- update{u, err}
	}()
	return done
}

func renewing(d Device) bool {
	return d.Download != nil && d.Download.State == Downloading && d.Download.Bytes == 5
}

func untouched(t *testing.T, m *Manager) {
	t.Helper()
	list, err := m.Snapshots(t.Context())
	d, derr := m.Get(t.Context())
	if err != nil || derr != nil || len(list) != 0 || d.State != devices.Running || d.ImageID != fake.DefaultImageID || d.Download != nil || d.Work != nil {
		t.Fatalf("%+v %v %v %v", d, list, err, derr)
	}
}

func TestThePhoneRunsWhileItsUpdateIsDownloaded(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, next := renewEnv(t)
	stops := 0
	m.p = &halting{Provider: p, stopped: func() { stops++ }}
	done := updating(ctx, m)
	d := until(t, m, "downloading", renewing)
	if !d.Download.Update || !d.Download.Unpacking || d.Download.Total != 20 || d.State != devices.Running || d.Work != nil || stops != 0 {
		t.Fatalf("%+v %+v, stopped %d times", d, d.Download, stops)
	}
	if _, err := m.UpdateImage(ctx, time.Second); !errors.Is(err, devices.ErrState) {
		t.Fatal("two at once:", err)
	}
	if f, err := m.Fault(ctx); err != nil || f.Code != "" {
		t.Fatalf("%+v %v", f, err)
	}
	if err := errors.Join(m.Restart(ctx), copied(ctx, m, "Mine")); err != nil {
		t.Fatal("the download holds the phone up:", err)
	}
	next <- nil
	if r := <-done; r.err != nil || !r.u.Changed || r.u.To != newer {
		t.Fatalf("%+v", r)
	}
	if d, err := m.Get(ctx); err != nil || d.Download != nil || d.ImageID != newer || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
}

type halting struct {
	*fake.Provider
	stopped func()
}

func (p *halting) Stop(ctx context.Context, id string) error {
	p.stopped()
	return p.Provider.Stop(ctx, id)
}

func TestAnImageThatIsHereAlreadyStopsNothingAndShowsNoDownload(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, _ := clocked(t)
	m.p = &halting{Provider: p, stopped: func() { t.Error("the phone was stopped for nothing") }}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	p.OnPullImage(func(ctx context.Context, said func(devices.Fetched)) error {
		said(devices.Fetched{})
		if d, err := m.Get(ctx); err != nil || d.Download != nil {
			t.Errorf("%+v %v", d.Download, err)
		}
		return nil
	})
	if u, err := m.UpdateImage(ctx, time.Second); err != nil || u.Changed || u.To != fake.DefaultImageID {
		t.Fatalf("%+v %v", u, err)
	}
	untouched(t, m)
}

func TestAnImageThePhoneAlreadyRunsOnIsNotInstalledAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, next := renewEnv(t)
	go func() { next <- nil }()
	ch, err := m.ImagePending(ctx)
	if err != nil || !ch.Changed || ch.To != newer {
		t.Fatalf("%+v %v", ch, err)
	}
	if u, err := m.InstallImage(ctx, ch.To, 5*time.Second); err != nil || !u.Changed || u.To != newer {
		t.Fatalf("%+v %v", u, err)
	}
	m.p = &halting{Provider: p, stopped: func() { t.Error("the phone was stopped for nothing") }}
	if u, err := m.InstallImage(ctx, ch.To, time.Second); err != nil || u.Changed || u.To != newer {
		t.Fatalf("%+v %v", u, err)
	}
	if list, err := m.Snapshots(ctx); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
}

func TestAnUpdateWhoseDownloadFailsTriesAgainAndLeavesThePhoneAlone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, _, next := renewEnv(t)
	m.renewWait = 2 * time.Second
	asked, leave := context.WithCancel(ctx)
	done := updating(asked, m)
	next <- devices.ErrDownload
	d := until(t, m, "failed", func(d Device) bool { return d.Download != nil && d.Download.State == DownloadFailed })
	if !d.Download.Update || d.Download.Code != "failed" || d.Download.NextTry != d.Download.FailedAt+2 || d.Download.Unpacking || d.State != devices.Running {
		t.Fatalf("%+v %+v", d, d.Download)
	}
	leave()
	if r := <-done; !errors.Is(r.err, context.Canceled) {
		t.Fatal(r.err)
	}
	untouched(t, m)

	m.renewWait = time.Millisecond
	done = updating(ctx, m)
	for range renewTries {
		next <- devices.ErrDownload
	}
	if r := <-done; !errors.Is(r.err, devices.ErrDownload) {
		t.Fatal(r.err)
	}
	untouched(t, m)

	done = updating(ctx, m)
	next <- devices.ErrDiskFull
	if r := <-done; !errors.Is(r.err, devices.ErrDiskFull) {
		t.Fatal("a full disk is tried again:", r.err)
	}
	untouched(t, m)

	done = updating(ctx, m)
	next <- devices.ErrDownload
	next <- nil
	if r := <-done; r.err != nil || !r.u.Changed {
		t.Fatalf("%+v", r)
	}
}

func TestACancelledDownloadOfAnUpdateLeavesThePhoneAlone(t *testing.T) {
	t.Parallel()
	m, _, _ := renewEnv(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := updating(ctx, m)
	until(t, m, "downloading", renewing)
	cancel()
	if r := <-done; !errors.Is(r.err, context.Canceled) {
		t.Fatal(r.err)
	}
	untouched(t, m)
}

func TestTheOwnersWordDuringTheDownloadOfAnUpdateCounts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for name, on := range map[string]bool{"turned off": false, "turned on": true} {
		m, _, next := renewEnv(t)
		turn, state, desired := m.Stop, devices.Stopped, desiredStopped
		if on {
			if err := m.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			turn, state, desired = m.Start, devices.Running, desiredRunning
		}
		done := updating(ctx, m)
		until(t, m, "downloading", renewing)
		if err := turn(ctx); err != nil {
			t.Fatal(name, err)
		}
		if d, err := m.Get(ctx); err != nil || d.State != state || !renewing(d) {
			t.Fatalf("%s: not done at once: %+v %v", name, d, err)
		}
		next <- nil
		if r := <-done; r.err != nil || !r.u.Changed {
			t.Fatalf("%s: %+v", name, r)
		}
		if d, err := m.Get(ctx); err != nil || d.State != state || d.Desired != desired || d.ImageID != newer {
			t.Fatalf("%s: %+v %v", name, d, err)
		}
	}
}

func TestTheSpaceForTheCopyIsCheckedAgainAfterTheDownload(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, _, next := renewEnv(t)
	free := int64(1 << 40)
	m.free = func() (int64, error) { return free, nil }
	done := updating(ctx, m)
	until(t, m, "downloading", renewing)
	free = 0
	next <- nil
	if r := <-done; !errors.Is(r.err, ErrNoSpace) {
		t.Fatal(r.err)
	}
	untouched(t, m)
}
