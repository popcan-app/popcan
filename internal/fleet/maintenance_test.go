package fleet

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

var errKilled = errors.New("the server is killed")

type dyingProvider struct {
	*fake.Provider
	at   string
	size int64
	row  func() db.Device
	last db.Device
}

func (p *dyingProvider) die(at string) {
	if p.at == at {
		p.last = p.row()
		panic(errKilled)
	}
}

func (p *dyingProvider) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	p.die("before the copy")
	s, err := p.Provider.CreateSnapshot(ctx, id, name, peer)
	p.die("in the copy")
	s.Size = p.size
	return s, err
}

func (p *dyingProvider) ListSnapshots(ctx context.Context, id string) ([]devices.Snapshot, error) {
	list, err := p.Provider.ListSnapshots(ctx, id)
	for i := range list {
		list[i].Size = 0
	}
	return list, err
}

func (p *dyingProvider) RestoreSnapshot(ctx context.Context, id, snap string) error {
	p.die("in the restore")
	return p.Provider.RestoreSnapshot(ctx, id, snap)
}

func (p *dyingProvider) UpdateImage(ctx context.Context, id, ref string) (devices.ImageChange, error) {
	p.die("before the new image")
	ch, err := p.Provider.UpdateImage(ctx, id, ref)
	p.die("on the new image")
	return ch, err
}

func (p *dyingProvider) Stop(ctx context.Context, id string) error {
	err := p.Provider.Stop(ctx, id)
	p.die("off")
	return err
}

type killed struct {
	p  *dyingProvider
	st *store.Store
	c  *testClock
	m  *Manager
}

func dying(t *testing.T) *killed {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	k := &killed{p: &dyingProvider{Provider: fake.New(c.now)}, st: st, c: c}
	k.p.row = func() db.Device {
		r, err := st.Q.GetDevice(context.Background(), PhoneID)
		if err != nil {
			t.Error(err)
		}
		return r
	}
	k.m = k.server()
	t.Cleanup(func() {
		k.m.reviving.Wait()
		_ = k.m.Close()
		_ = k.p.Close()
		_ = st.Close()
	})
	return k
}

func (k *killed) server() *Manager {
	return New(Options{Provider: k.p, Queries: k.st.Q, Now: k.c.now})
}

// kill ends the server at a point of its work. What its deferred calls still store is taken back.
func (k *killed) kill(t *testing.T, at string, f func() error) {
	t.Helper()
	k.p.at = at
	func() {
		defer func() {
			if r := recover(); r != any(errKilled) {
				t.Fatalf("not killed %s: %v", at, r)
			}
		}()
		_ = f()
	}()
	k.p.at = ""
	if _, err := k.st.DB.ExecContext(t.Context(), "UPDATE devices SET state = ?, maintenance = ?", k.p.last.State, k.p.last.Maintenance); err != nil {
		t.Fatal(err)
	}
	_ = k.m.Close()
	k.m = k.server()
}

func (k *killed) boot(t *testing.T) {
	t.Helper()
	for range 6 {
		k.m.resumed.Store(k.m.resume(t.Context()))
		k.m.reviving.Wait()
		if k.m.resumed.Load() {
			k.m.reconcile(t.Context())
			k.m.reviving.Wait()
			return
		}
		k.c.add(time.Minute)
	}
	t.Fatal("the server never took the phone up")
}

func (k *killed) want(t *testing.T, state devices.State, desired, image string) {
	t.Helper()
	d, err := k.m.Get(t.Context())
	if err != nil || d.State != state || d.Desired != desired || d.ImageID != image {
		t.Fatalf("%+v %v, want %s, desired %s, on %s", d, err, state, desired, image)
	}
	if r, err := k.m.row(t.Context()); err != nil || r.Maintenance != "" {
		t.Fatalf("maintenance is left: %q %v", r.Maintenance, err)
	}
}

func TestAServerThatEndsDuringItsOwnWorkFinishesItAndTurnsThePhoneOn(t *testing.T) {
	t.Parallel()
	const next = "sha256:fake0002"
	update := func(m *Manager, _ string) error {
		_, err := m.UpdateImage(context.Background(), 5*time.Second)
		return err
	}
	copied := func(m *Manager, _ string) error {
		return m.Paused(context.Background(), WorkCopy, func() error {
			_, err := m.CreateSnapshot(context.Background(), "backup")
			return err
		})
	}
	restored := func(m *Manager, snap string) error {
		return m.Paused(context.Background(), WorkRestore, func() error { return m.RestoreSnapshot(context.Background(), snap) })
	}
	for _, c := range []struct {
		name, at  string
		do        func(m *Manager, snap string) error
		sick      bool
		image     string
		snapshots int
	}{
		{"restart", "off", func(m *Manager, _ string) error { return m.Restart(context.Background()) }, false, fake.DefaultImageID, 1},
		{"copy", "before the copy", copied, false, fake.DefaultImageID, 1},
		{"half a copy", "in the copy", copied, false, fake.DefaultImageID, 1},
		{"restore", "in the restore", restored, false, fake.DefaultImageID, 1},
		{"update, not begun", "before the new image", update, false, fake.DefaultImageID, 1},
		{"update, half a copy", "in the copy", update, false, fake.DefaultImageID, 1},
		{"update to a good image", "on the new image", update, false, next, 2},
		{"update to a bad image", "on the new image", update, true, fake.DefaultImageID, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			k := dying(t)
			ctx := t.Context()
			mine, err := k.m.CreateSnapshot(ctx, "Mine")
			if err != nil {
				t.Fatal(err)
			}
			if err := k.m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			k.p.PublishImage(fake.DefaultImage, next, !c.sick)
			k.kill(t, c.at, func() error { return c.do(k.m, mine.ID) })
			if strings.HasSuffix(c.name, "half a copy") {
				if list, err := k.m.Snapshots(ctx); err != nil || len(list) != 1 || list[0].ID != mine.ID {
					t.Fatalf("half a copy is listed: %+v %v", list, err)
				}
			}
			if c.at == "in the restore" {
				uninstall(t, k.p.Provider)
			}
			k.boot(t)
			k.want(t, devices.Running, desiredRunning, c.image)
			list, err := k.m.Snapshots(ctx)
			if err != nil || len(list) != c.snapshots || !slices.ContainsFunc(list, func(s devices.Snapshot) bool { return s.ID == mine.ID }) {
				t.Fatalf("snapshots %+v %v", list, err)
			}
			if n := len(k.p.Device(PhoneID).State().Packages); n == 0 {
				t.Fatal("the phone runs on half of its data")
			}
		})
	}
}

func TestTheSizeOfAnUpdatesCopySurvivesTheServer(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for name, healthy := range map[string]bool{"a good image": true, "a bad image": false} {
		k := dying(t)
		k.p.size = 7 << 30
		if err := k.m.Start(ctx); err != nil {
			t.Fatal(err)
		}
		k.p.PublishImage(fake.DefaultImage, "sha256:fake0002", healthy)
		k.kill(t, "on the new image", func() error { _, err := k.m.UpdateImage(ctx, 5*time.Second); return err })
		sizes := []int64{}
		k.m.updated = func(ctx context.Context) {
			list, err := k.m.Snapshots(ctx)
			if err != nil {
				t.Error(err)
			}
			for _, s := range list {
				sizes = append(sizes, s.Size)
			}
		}
		k.boot(t)
		if !slices.Equal(sizes, []int64{k.p.size}) {
			t.Errorf("%s: the copy is listed with %v", name, sizes)
		}
	}
}

// uninstall leaves the phone without the app it had, as data restored half way would.
func uninstall(t *testing.T, p *fake.Provider) {
	t.Helper()
	ctx := t.Context()
	m := New(Options{Provider: p, Queries: memory(t).Q})
	defer m.Close()
	r, err := m.row(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(p.WriteToken(ctx, PhoneID, r.SidecarToken), p.Start(ctx, PhoneID)); err != nil {
		t.Fatal(err)
	}
	c, release, err := m.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := c.Uninstall(ctx, "com.example.notes", false); err != nil {
		t.Fatal(err)
	}
	if n := len(p.Device(PhoneID).State().Packages); n != 0 {
		t.Fatal("packages left:", n)
	}
	if err := p.Stop(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
}

func memory(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestTheOwnersWordDuringMaintenanceCounts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, _ := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	state := func() devices.State {
		t.Helper()
		d, err := p.Get(ctx, PhoneID)
		if err != nil {
			t.Fatal(err)
		}
		return d.State
	}
	if err := m.Paused(ctx, WorkCopy, func() error {
		m.resumed.Store(true)
		m.reconcile(ctx)
		m.reviving.Wait()
		if d, err := m.Get(ctx); err != nil || d.State != devices.Stopped || d.Desired != desiredRunning {
			t.Fatalf("while paused: %+v %v", d, err)
		}
		if err := m.Restart(ctx); !errors.Is(err, devices.ErrState) {
			t.Fatal("restarted in the middle", err)
		}
		return m.Stop(ctx)
	}); err != nil || state() != devices.Stopped {
		t.Fatal("the owner turned it off meanwhile", state(), err)
	}
	if err := m.Paused(ctx, WorkCopy, func() error {
		if err := m.Start(ctx); err != nil || state() != devices.Stopped {
			t.Fatal("started in the middle", err)
		}
		return nil
	}); err != nil || state() != devices.Running {
		t.Fatal("the owner turned it on meanwhile", state(), err)
	}
}

func TestMaintenanceThatCannotBeFinishedIsGivenUp(t *testing.T) {
	t.Parallel()
	k := dying(t)
	ctx := t.Context()
	if err := k.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for _, left := range []string{"not json", `{"kind":"unknown"}`, `{"kind":"restore","snapshot":"gone"}`, `{"kind":"rollback","snapshot":"gone","image":"sha256:gone"}`, `{"kind":"restore","tries":3}`} {
		if _, err := k.st.DB.ExecContext(ctx, "UPDATE devices SET maintenance = ?", left); err != nil {
			t.Fatal(err)
		}
		if _, err := k.m.UpdateImage(ctx, time.Second); err == nil {
			t.Fatal("new work over unfinished work")
		}
		_ = k.m.Close()
		k.m = k.server()
		k.boot(t)
		k.want(t, devices.Running, desiredRunning, fake.DefaultImageID)
	}
}

func TestWorkWhoseEndWasNotStoredDoesNotKeepThePhoneOff(t *testing.T) {
	t.Parallel()
	k := dying(t)
	ctx := t.Context()
	if err := k.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	k.m.resumed.Store(true)
	if err := errors.Join(k.p.Provider.Stop(ctx, PhoneID), k.m.write(ctx, chore{Kind: choreCopy})); err != nil {
		t.Fatal(err)
	}
	k.m.job.Lock()
	k.m.takeUp(ctx)
	k.m.reviving.Wait()
	if r, err := k.m.row(ctx); err != nil || r.Maintenance == "" {
		t.Fatal("work that still runs was finished by another", err)
	}
	k.m.job.Unlock()
	k.m.takeUp(ctx)
	k.m.reviving.Wait()
	k.want(t, devices.Running, desiredRunning, fake.DefaultImageID)
}

func TestAPhoneTheOwnerStoppedIsNotStartedAgain(t *testing.T) {
	m, p, c, _ := halfEnv(t)
	ctx := t.Context()
	m.resumed.Store(true)
	if err := p.Provider.Stop(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
	p.set(false, true)
	for range 360 {
		m.reconcile(ctx)
		m.reviving.Wait()
		c.add(10 * time.Second)
	}
	if n := p.count() - 1; n != reviveTries {
		t.Fatal("tries in an hour:", n)
	}
	p.set(false, false)
	if err := m.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	if d, err := m.Get(ctx); err != nil || d.State != devices.Running {
		t.Fatal(d.State, err)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	n := p.count()
	c.add(time.Hour)
	m.reconcile(ctx)
	m.reviving.Wait()
	if p.count() != n {
		t.Fatal("a phone the owner stopped was started")
	}
}

func TestAStartGivesTheContainerTheTokenOfTheRow(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, _ := clocked(t)
	if _, err := p.Create(ctx, devices.Spec{ID: PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: "pcs_0123456789012345678901234567890123456789"}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(m.Start(ctx), m.WaitReady(ctx, 5*time.Second)); err != nil {
		t.Fatal("the phone cannot be reached", err)
	}
}

type watchedProvider struct {
	*fake.Provider
	started func()
}

func (p *watchedProvider) Start(ctx context.Context, id string) error {
	if p.started != nil {
		p.started()
	}
	return p.Provider.Start(ctx, id)
}

func TestTurningThePhoneOffWhileItsNewImageIsCheckedKeepsTheImage(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := &watchedProvider{Provider: fake.New(time.Now)}
	t.Cleanup(func() { _ = p.Close() })
	m := New(Options{Provider: p, Queries: memory(t).Q})
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	p.PublishImage(fake.DefaultImage, "sha256:fake0002", true)
	off := make(chan error, 1)
	p.started = func() {
		p.started = nil
		go func() { off <- m.Stop(ctx) }()
	}
	u, err := m.UpdateImage(ctx, 2*time.Second)
	if serr := <-off; serr != nil {
		t.Fatal(serr)
	}
	if err != nil || u.RolledBack {
		t.Fatalf("the good image is rolled back: %+v %v", u, err)
	}
	if d, err := m.Get(ctx); err != nil || d.State != devices.Stopped || d.Desired != desiredStopped || d.ImageID != "sha256:fake0002" {
		t.Fatalf("%+v %v", d, err)
	}
}
