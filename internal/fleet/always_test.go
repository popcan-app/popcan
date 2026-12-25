package fleet

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (m *Manager) settled(ctx context.Context) {
	m.reconcile(ctx)
	m.reviving.Wait()
}

func TestAPhoneThatKeepsStoppingIsLeftOffAfterFiveTriesInAnHour(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, c := range []struct {
		name  string
		every time.Duration
		gives bool
	}{{"at once", time.Minute, true}, {"every quarter of an hour", 15 * time.Minute, false}} {
		t.Run(c.name, func(t *testing.T) {
			m, p, clock := clocked(t)
			var told atomic.Int32
			m.onGaveUp = func() { told.Add(1) }
			if err := m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			m.resumed.Store(true)
			fails := 0
			for range 20 {
				if state(t, m) == devices.Running {
					fails++
				}
				if err := p.Stop(ctx, PhoneID); err != nil {
					t.Fatal(err)
				}
				clock.add(c.every)
				for range 40 {
					m.settled(ctx)
					clock.add(time.Second)
				}
			}
			d, err := m.Get(ctx)
			if err != nil || d.GaveUp != c.gives || d.Desired != desiredRunning {
				t.Fatalf("%+v %v", d, err)
			}
			if !c.gives {
				if fails != 20 || told.Load() != 0 {
					t.Fatal("left off", fails, told.Load())
				}
				return
			}
			if told.Load() != 1 || d.State != devices.Failed {
				t.Fatal("told", told.Load(), d.State)
			}
			if err := m.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			if d, _ := m.Get(ctx); d.GaveUp || d.OffSince == 0 {
				t.Fatalf("the owner turned it off, nothing else did: %+v", d)
			}
			if err := m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			if err := p.Stop(ctx, PhoneID); err != nil {
				t.Fatal(err)
			}
			m.settled(ctx)
			if d, _ := m.Get(ctx); d.GaveUp || d.State != devices.Running {
				t.Fatalf("the owner's start does not begin anew: %+v", d)
			}
		})
	}
}

func state(t *testing.T, m *Manager) devices.State {
	t.Helper()
	d, err := m.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d.State
}

func TestOnlyTheOwnerTurnsThePhoneOnAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, _, c := clocked(t)
	if err := errors.Join(m.Start(ctx), m.WaitReady(ctx, 5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Get(ctx); m.Off(ctx) || d.OffSince != 0 {
		t.Fatal("off while it runs")
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	off := c.now().Unix()
	if err := m.Restart(ctx); !errors.Is(err, ErrOff) || !errors.Is(err, ErrNotRunning) {
		t.Fatal("a restart turned it on:", err)
	}
	if err := m.WaitReady(ctx, time.Minute); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
	if _, _, err := m.Acquire(ctx); !errors.Is(err, ErrOff) {
		t.Fatal("agents are not told that the owner turned it off:", err)
	}
	m.resumed.Store(m.resume(ctx))
	c.add(time.Hour)
	m.settled(ctx)
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Get(ctx); d.State != devices.Stopped || d.OffSince != off || !m.Off(ctx) {
		t.Fatalf("%+v, off since %d", d, off)
	}
}

func TestAReminderAfterADayAndThenWeekly(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, _, c := clocked(t)
	const day = 24 * time.Hour
	told := []time.Duration{}
	begin := c.now()
	broken := false
	look := func(days int) {
		t.Helper()
		for range days * 24 {
			c.add(time.Hour)
			err := m.RemindOff(ctx, func(since time.Time) error {
				if !since.Equal(begin) {
					t.Errorf("since %v, want %v", since, begin)
				}
				if broken {
					return errors.New("no inbox")
				}
				told = append(told, c.now().Sub(begin))
				return nil
			})
			if err != nil && !broken {
				t.Fatal(err)
			}
		}
	}
	look(3)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	look(3)
	if len(told) != 0 {
		t.Fatal("a phone nobody turned off:", told)
	}
	begin = c.now()
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	broken = true
	look(2)
	broken = false
	look(14)
	if want := []time.Duration{2*day + time.Hour, 9*day + time.Hour}; !slices.Equal(told, want) {
		t.Fatalf("told after %v, want %v", told, want)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	begin, told = c.now(), nil
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	look(1)
	if !slices.Equal(told, []time.Duration{day}) {
		t.Fatal("the next time:", told)
	}
}

func TestACopyAndARestoreGoOnWithoutWhoAsked(t *testing.T) {
	t.Parallel()
	m, p, _ := clocked(t)
	ctx, leave := context.WithCancel(t.Context())
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.StartCopy(ctx, "Mine"); err != nil {
		t.Fatal(err)
	}
	leave()
	m.jobs.Wait()
	ctx = t.Context()
	list, err := m.Snapshots(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Mine" {
		t.Fatal(list, err)
	}
	d, err := m.Get(ctx)
	if err != nil || d.State != devices.Running || d.Work != nil || d.LastWork == nil || d.LastWork.Kind != WorkCopy || d.LastWork.Error != "" {
		t.Fatalf("%+v %v", d, err)
	}
	for snap, want := range map[string]error{"gone": devices.ErrNotFound, list[0].ID: nil} {
		if err := m.StartRestore(ctx, snap); !errors.Is(err, want) {
			t.Fatal(snap, err)
		}
	}
	m.jobs.Wait()
	if d, _ := m.Get(ctx); d.State != devices.Running || d.LastWork.Kind != WorkRestore || d.LastWork.Error != "" {
		t.Fatalf("%+v", d)
	}
	for _, name := range []string{"", " " + updateSnapshotName} {
		if err := m.StartCopy(ctx, name); !errors.Is(err, devices.ErrInvalid) {
			t.Fatal(name, err)
		}
	}
	if err := m.Paused(ctx, WorkUpdate, func() error {
		if d, _ := m.Get(ctx); d.Work == nil || d.Work.Kind != WorkUpdate {
			t.Fatalf("%+v", d.Work)
		}
		return m.StartCopy(ctx, "Second")
	}); !errors.Is(err, devices.ErrState) {
		t.Fatal("two at once:", err)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.StartCopy(ctx, "Off"); err != nil {
		t.Fatal(err)
	}
	m.jobs.Wait()
	if d, _ := p.Get(ctx, PhoneID); d.State != devices.Stopped {
		t.Fatal("a copy turned the phone on")
	}
}

type fullProvider struct{ *fake.Provider }

func (fullProvider) CreateSnapshot(context.Context, string, string, *uint32) (devices.Snapshot, error) {
	return devices.Snapshot{}, devices.ErrUnavailable
}

type blindProvider struct{ *fake.Provider }

func (blindProvider) DataUsage(context.Context, string) (int64, error) {
	return 0, devices.ErrUnavailable
}

type deadAfterCopy struct {
	*fake.Provider
	stuck atomic.Bool
}

func (p *deadAfterCopy) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	p.stuck.Store(true)
	return p.Provider.CreateSnapshot(ctx, id, name, peer)
}

func (p *deadAfterCopy) Start(ctx context.Context, id string) error {
	if p.stuck.Load() {
		return devices.ErrUnavailable
	}
	return p.Provider.Start(ctx, id)
}

func TestACopyIsNotCalledFailedWhenOnlyThePhoneDoesNotStart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, _ := clocked(t)
	m.p = &deadAfterCopy{Provider: p}
	if err := errors.Join(m.Start(ctx), m.StartCopy(ctx, "Mine")); err != nil {
		t.Fatal(err)
	}
	m.jobs.Wait()
	list, err := m.Snapshots(ctx)
	if d, derr := m.Get(ctx); err != nil || derr != nil || len(list) != 1 || d.State == devices.Running || d.LastWork == nil || d.LastWork.Error != "" {
		t.Fatalf("%v %v %+v %v", list, err, d, derr)
	}
}

func TestAReminderDoesNotTouchAPhoneTurnedOnMeanwhile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, _, c := clocked(t)
	if err := errors.Join(m.Start(ctx), m.Stop(ctx)); err != nil {
		t.Fatal(err)
	}
	c.add(2 * remindFirst)
	if err := m.RemindOff(ctx, func(time.Time) error { return m.Start(ctx) }); err != nil {
		t.Fatal(err)
	}
	if d, err := m.Get(ctx); err != nil || d.OffSince != 0 {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestAFailedCopyBringsThePhoneBackAndSaysSo(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, _ := clocked(t)
	m.p = fullProvider{p}
	if err := errors.Join(m.Start(ctx), m.StartCopy(ctx, "Mine")); err != nil {
		t.Fatal(err)
	}
	m.jobs.Wait()
	if d, err := m.Get(ctx); err != nil || d.State != devices.Running || d.LastWork == nil || d.LastWork.Error != "failed" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestTheSpaceForACopyIsCheckedBeforeThePhoneStops(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, _ := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	const size = 10 << 30
	p.SetDataUsage(PhoneID, size)
	p.PublishImage(fake.DefaultImage, "sha256:fake0002", true)
	free := int64(size + copySpare)
	m.free = func() (int64, error) { return free, nil }
	if err := m.StartCopy(ctx, "Mine"); !errors.Is(err, ErrNoSpace) {
		t.Fatal(err)
	}
	if _, err := m.UpdateImage(ctx, time.Second); !errors.Is(err, ErrNoSpace) {
		t.Fatal(err)
	}
	if state(t, m) != devices.Running || m.Room(ctx) == nil {
		t.Fatal("the phone was stopped for nothing")
	}
	free = 2 * size
	if err := m.Room(ctx); err != nil {
		t.Fatal(err)
	}
	m.free = func() (int64, error) { return 0, errors.New("no disk") }
	if err := m.Room(ctx); err != nil {
		t.Fatal("a free space nobody can read refuses a copy:", err)
	}
	m.free = func() (int64, error) { return 0, nil }
	m.p = blindProvider{p}
	if err := m.Room(ctx); err != nil {
		t.Fatal("a size nobody can read refuses a copy:", err)
	}
}

func TestAPhoneTurnedOffStaysOffAcrossServers(t *testing.T) {
	t.Parallel()
	k := dying(t)
	ctx := t.Context()
	if err := errors.Join(k.m.Start(ctx), k.m.Stop(ctx)); err != nil {
		t.Fatal(err)
	}
	if err := k.st.Q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{Maintenance: `{"kind":"copy"}`, ID: PhoneID}); err != nil {
		t.Fatal(err)
	}
	_ = k.m.Close()
	k.m = k.server()
	k.boot(t)
	k.want(t, devices.Stopped, desiredStopped, fake.DefaultImageID)
}
