package fleet

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// distant is a phone on another machine: questions fail with ask, orders with tell. With done the orders are carried out
// all the same.
type distant struct {
	devices.Full
	fake *fake.Provider

	mu        sync.Mutex
	ask, tell error
	done      bool
	starts    int
	asks      int
	far, mute bool
}

type farVolumes struct{ devices.VolumeKeeper }

func (farVolumes) DataVolume(string) string { return "" }

func (p *distant) Volumes(context.Context) (devices.VolumeKeeper, error) {
	if p.far {
		return farVolumes{p.fake}, nil
	}
	return p.fake, nil
}

func (p *distant) set(ask, tell error, done bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ask, p.tell, p.done = ask, tell, done
}

func (p *distant) asked() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asks++
	return p.ask
}

func (p *distant) order(f func() error) error {
	p.mu.Lock()
	err, done := p.tell, p.done
	p.mu.Unlock()
	if err == nil {
		return f()
	}
	if done {
		_ = f()
	}
	return err
}

func (p *distant) Get(ctx context.Context, id string) (devices.Device, error) {
	if err := p.asked(); err != nil {
		return devices.Device{}, err
	}
	if p.mute {
		<-ctx.Done()
		return devices.Device{}, ctx.Err()
	}
	return p.Full.Get(ctx, id)
}

func (p *distant) Create(ctx context.Context, s devices.Spec) (d devices.Device, err error) {
	err = p.order(func() error { d, err = p.Full.Create(ctx, s); return err })
	return d, err
}

func (p *distant) Start(ctx context.Context, id string) error {
	p.mu.Lock()
	p.starts++
	p.mu.Unlock()
	return p.order(func() error { return p.Full.Start(ctx, id) })
}

func (p *distant) Stop(ctx context.Context, id string) error {
	return p.order(func() error { return p.Full.Stop(ctx, id) })
}

func (p *distant) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (s devices.Snapshot, err error) {
	err = p.order(func() error { s, err = p.Full.CreateSnapshot(ctx, id, name, peer); return err })
	return s, err
}

func (p *distant) RestoreSnapshot(ctx context.Context, id, snap string) error {
	return p.order(func() error { return p.Full.RestoreSnapshot(ctx, id, snap) })
}

func (p *distant) UpdateImage(ctx context.Context, id, ref string) (c devices.ImageChange, err error) {
	err = p.order(func() error { c, err = p.Full.UpdateImage(ctx, id, ref); return err })
	return c, err
}

func (p *distant) PullImage(ctx context.Context, id string, said func(devices.Fetched)) (c devices.ImageChange, err error) {
	err = p.order(func() error { c, err = p.Full.PullImage(ctx, id, said); return err })
	return c, err
}

func (p *distant) started() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.starts
}

func distantEnv(t *testing.T, on bool) (*Manager, *distant, *testClock) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	f := fake.New(c.now)
	p := &distant{Full: devices.Fill(f), fake: f}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now, Orders: filepath.Join(t.TempDir(), "order")})
	t.Cleanup(func() {
		m.reviving.Wait()
		_ = m.Close()
		_ = f.Close()
		_ = st.Close()
	})
	if on {
		if err := m.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		ticks(t, m, c, 1)
	}
	return m, p, c
}

// ticks are passes of Run, ten seconds apart.
func ticks(t *testing.T, m *Manager, c *testClock, n int) {
	t.Helper()
	for range n {
		m.takeUp(t.Context())
		m.reviving.Wait()
		m.fetchAhead(t.Context())
		m.reviving.Wait()
		m.reconcile(t.Context())
		m.reviving.Wait()
		m.goOn(t.Context())
		m.reviving.Wait()
		c.add(10 * time.Second)
	}
}

func seen(t *testing.T, m *Manager) Device {
	t.Helper()
	d, err := m.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestThePanelDoesNotWaitForASilentMachine(t *testing.T) {
	t.Parallel()
	m, p, _ := distantEnv(t, true)
	p.far, m.glance = true, 20*time.Millisecond
	was, err := m.Glance(t.Context())
	if err != nil || was.State != devices.Running {
		t.Fatalf("%+v %v", was, err)
	}
	p.mute = true
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	if d, err := m.Glance(ctx); err != nil || d.State != devices.Running || d.Away != nil || ctx.Err() != nil {
		t.Fatalf("%+v %v", d, err)
	}
	m.mu.Lock()
	silent := m.silent
	m.mu.Unlock()
	if !silent.IsZero() {
		t.Error("a short look counts as silence")
	}
	left, leave := context.WithCancel(t.Context())
	leave()
	if _, err := m.Glance(left); err == nil {
		t.Error("an answer for a caller who left")
	}
}

func TestAPhoneWhoseMachineIsAwayHasNotFailed(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	ctx := t.Context()
	starts := p.started()
	p.set(wire.ErrAway, wire.ErrAway, false)
	ticks(t, m, c, 1)
	if d := seen(t, m); d.Away != nil || d.State != devices.Running {
		t.Fatalf("away at once: %+v", d)
	}
	ticks(t, m, c, 400)
	d := seen(t, m)
	if d.Away == nil || d.Away.Code != AwayLine || d.Away.Since != 1_700_000_010 || d.State != devices.Running || d.Connected || d.Booting || d.GaveUp {
		t.Fatalf("%+v %+v", d, d.Away)
	}
	asks := p.asks
	if d, err := m.Seen(ctx); err != nil || d.Away == nil || d.State != devices.Running || p.asks != asks {
		t.Fatalf("everybody asks a machine that is silent: %+v %v", d, err)
	}
	if p.started() != starts || len(m.downs) != 0 {
		t.Fatalf("started %d times, counted %d", p.started()-starts, len(m.downs))
	}
	if f, err := m.Fault(ctx); err != nil || f.Code != "" {
		t.Fatalf("%+v %v", f, err)
	}
	if m.Running() {
		t.Fatal("what needs the phone does not wait")
	}
	err := m.Do(ctx, func(*deviceapi.Client) error { return nil })
	if !errors.Is(err, ErrAway) || !errors.Is(err, ErrNotRunning) || errors.Is(err, ErrOff) || m.Off(ctx) {
		t.Fatal(err)
	}
	if err := m.WaitReady(ctx, time.Minute); !errors.Is(err, ErrAway) {
		t.Fatal(err)
	}
	p.set(nil, nil, false)
	ticks(t, m, c, 1)
	if err := m.WaitReady(ctx, 10*time.Second); err != nil || seen(t, m).Away != nil || p.started() != starts {
		t.Fatal(err, p.started())
	}
}

func TestAServerThatStartsWhileTheMachineIsAwaySaysSoAtOnce(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, false)
	p.set(wire.ErrAway, wire.ErrAway, false)
	if err := m.Start(t.Context()); err != nil {
		t.Fatal("the owner's word waits:", err)
	}
	if _, err := m.q.PhonePlace(t.Context(), db.PhonePlaceParams{Machine: "m_1", ID: PhoneID}); err != nil {
		t.Fatal(err)
	}
	if d := seen(t, m); d.Away == nil || d.Away.Machine != "m_1" || d.Desired != desiredRunning || d.State != devices.Stopped {
		t.Fatalf("%+v", d)
	}
	ticks(t, m, c, 50)
	p.set(nil, nil, false)
	ticks(t, m, c, 2)
	if d := seen(t, m); d.State != devices.Running || d.Away != nil || p.started() != 1 {
		t.Fatalf("%+v, started %d times", d, p.started())
	}
}

func TestAStartThatWasCutOffIsTriedAgain(t *testing.T) {
	t.Parallel()
	for _, err := range []error{wire.ErrUnknown, wire.ErrAway} {
		m, p, c := distantEnv(t, true)
		if err := p.fake.Stop(t.Context(), PhoneID); err != nil {
			t.Fatal(err)
		}
		p.set(nil, err, false)
		ticks(t, m, c, 3)
		if d := seen(t, m); d.GaveUp {
			t.Fatalf("%v: %+v, counted %d", err, d, len(m.downs))
		}
		p.set(nil, nil, false)
		ticks(t, m, c, 2)
		if d := seen(t, m); d.State != devices.Running {
			t.Fatalf("%v: %+v", err, d)
		}
	}
}

func TestAPhoneThatBringsItsMachineDownIsGivenUp(t *testing.T) {
	t.Parallel()
	for _, err := range []error{wire.ErrUnknown, wire.ErrAway} {
		m, p, c := distantEnv(t, true)
		told := 0
		m.onGaveUp = func() { told++ }
		if err := p.fake.Stop(t.Context(), PhoneID); err != nil {
			t.Fatal(err)
		}
		starts := p.started()
		for range 20 {
			p.set(nil, err, false)
			ticks(t, m, c, 1)
			p.set(wire.ErrAway, wire.ErrAway, false)
			ticks(t, m, c, 5)
		}
		p.set(nil, nil, false)
		ticks(t, m, c, 10)
		if n := p.started() - starts; n > reviveTries+1 || !seen(t, m).GaveUp || told != 1 {
			t.Fatalf("%v: started %d times, told %d times: %+v", err, n, told, seen(t, m))
		}
		if err := m.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if d := seen(t, m); d.GaveUp || d.State != devices.Running {
			t.Fatalf("%+v", d)
		}
	}
}

func TestAStopWhileTheMachineIsAwayIsDoneLater(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{false, true} {
		m, p, c := distantEnv(t, false)
		ctx := t.Context()
		if _, err := m.row(ctx); err != nil {
			t.Fatal(err)
		}
		if again {
			if n, err := m.q.PhonePlace(ctx, db.PhonePlaceParams{Machine: "m_1", ID: PhoneID}); err != nil || n != 1 {
				t.Fatal(n, err)
			}
		}
		if err := m.Start(ctx); err != nil {
			t.Fatal(err)
		}
		ticks(t, m, c, 1)
		p.set(wire.ErrAway, wire.ErrAway, false)
		ticks(t, m, c, 10)
		if err := m.Stop(ctx); err != nil || !m.Off(ctx) {
			t.Fatal("the owner's word is not kept:", err)
		}
		ticks(t, m, c, 10)
		if again {
			m.owesStop.Store(false)
			m.resumed.Store(false)
		}
		p.set(nil, nil, false)
		ticks(t, m, c, 2)
		if d := seen(t, m); d.State != devices.Stopped || d.Desired != desiredStopped {
			t.Fatalf("%+v", d)
		}
		if err := p.fake.Start(ctx, PhoneID); err != nil {
			t.Fatal(err)
		}
		ticks(t, m, c, 3)
		if d := seen(t, m); d.State != devices.Running {
			t.Fatalf("stopped twice: %+v", d)
		}
	}
}

func TestAMachineThatListensToSomebodyElseIsLeftAlone(t *testing.T) {
	t.Parallel()
	for err, code := range map[error]string{wire.ErrTerm: AwayReplaced, wire.ErrPlacement: AwayMoved} {
		m, p, c := distantEnv(t, true)
		if err := p.fake.Stop(t.Context(), PhoneID); err != nil {
			t.Fatal(err)
		}
		starts := p.started()
		p.set(nil, err, false)
		ticks(t, m, c, 60)
		if d := seen(t, m); d.Away == nil || d.Away.Code != code || d.GaveUp || len(m.downs) != 0 {
			t.Fatalf("%v: %+v, counted %d", err, d, len(m.downs))
		}
		if n := p.started() - starts; n < 2 || n > 3 {
			t.Fatalf("%v: ordered %d times in ten minutes", err, n)
		}
		if got := m.Start(t.Context()); !errors.Is(got, err) {
			t.Fatalf("the owner is told %v", got)
		}
		p.set(nil, nil, false)
		if err := m.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if d := seen(t, m); d.Away != nil || d.State != devices.Running {
			t.Fatalf("%+v", d)
		}
	}
}

func TestAMachineOfAnotherVersionIsToldApart(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	starts := p.started()
	p.set(wire.ErrProtocol, wire.ErrProtocol, false)
	if d := seen(t, m); d.Away == nil || d.Away.Code != AwayVersion {
		t.Fatalf("%+v", d)
	}
	ticks(t, m, c, 30)
	p.set(nil, nil, false)
	ticks(t, m, c, 1)
	if d := seen(t, m); d.Away != nil || p.started() != starts {
		t.Fatalf("%+v, started %d times", d, p.started()-starts)
	}
}

func TestACopyWhoseEndNobodyKnowsIsNotListed(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, false)
	ctx := t.Context()
	if _, err := m.CreateSnapshot(ctx, "First"); err != nil {
		t.Fatal(err)
	}
	p.set(nil, wire.ErrUnknown, true)
	if _, err := m.CreateSnapshot(ctx, "Second"); !errors.Is(err, wire.ErrUnknown) {
		t.Fatal(err)
	}
	if list, err := m.Snapshots(ctx); err != nil || len(list) != 1 || list[0].Name != "First" {
		t.Fatalf("%+v %v", list, err)
	}
	p.set(nil, nil, false)
	ticks(t, m, c, 2)
	if list, err := p.ListSnapshots(ctx, PhoneID); err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if r, err := m.row(ctx); err != nil || r.Maintenance != "" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestARestoreGoesOnWhenTheMachineIsBack(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	ctx := t.Context()
	var told []error
	m.restored = func(_ context.Context, _ string, err error) { told = append(told, err) }
	var id string
	if err := m.Paused(ctx, WorkCopy, func() error {
		s, err := m.CreateSnapshot(ctx, "Mine")
		id = s.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p.set(wire.ErrAway, wire.ErrAway, false)
	if err := m.RestoreSnapshot(ctx, id); !errors.Is(err, wire.ErrAway) || len(told) != 0 {
		t.Fatal(err, told)
	}
	ticks(t, m, c, 50)
	p.set(nil, wire.ErrAway, false)
	ticks(t, m, c, 50)
	if len(told) != 0 {
		t.Fatal("given up:", told)
	}
	p.set(nil, nil, false)
	ticks(t, m, c, 2)
	if len(told) != 1 || told[0] != nil || seen(t, m).State != devices.Running {
		t.Fatal(told, seen(t, m))
	}
}

func TestAnUpdateOutlivesAMachineThatGoesAway(t *testing.T) {
	t.Parallel()
	for name, done := range map[string]bool{"the order was lost": false, "the answer was lost": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, p, c := distantEnv(t, true)
			ctx := t.Context()
			p.fake.PublishImage(fake.DefaultImage, newer, true)
			p.fake.OnUpdateImage(func() {})
			pulls := 0
			p.fake.OnPullImage(func(context.Context, func(devices.Fetched)) error { pulls++; return nil })
			m.copied = func(context.Context, devices.Snapshot) {}
			swap := &swapping{distant: p, at: func() { p.set(wire.ErrAway, wire.ErrAway, done) }}
			m.p = swap
			u, err := m.UpdateImage(ctx, 5*time.Second)
			if err != nil || !u.GoesOn || u.Changed || m.ordered() != 1 {
				t.Fatalf("%+v %v, order %d", u, err, m.ordered())
			}
			ticks(t, m, c, 30)
			if again, err := m.UpdateImage(ctx, 5*time.Second); err != nil || !again.GoesOn {
				t.Fatalf("%+v %v", again, err)
			}
			swap.at = nil
			p.set(nil, nil, false)
			ticks(t, m, c, 3)
			d := seen(t, m)
			want := map[bool]int{true: 1, false: 2}[done]
			if d.ImageID != newer || d.State != devices.Running || m.ordered() != 0 || m.owed.Load() != 0 || pulls != want {
				t.Fatalf("%+v, order %d, asked for the image %d times", d, m.ordered(), pulls)
			}
		})
	}
}

// swapping loses the line at the moment the image is swapped.
type swapping struct {
	*distant
	at func()
}

func (p *swapping) UpdateImage(ctx context.Context, id, ref string) (devices.ImageChange, error) {
	if p.at != nil {
		p.at()
	}
	return p.distant.UpdateImage(ctx, id, ref)
}

func TestANewImageIsNotTakenBackBecauseTheMachineWasAway(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	p.fake.PublishImage(fake.DefaultImage, newer, true)
	first := true
	m.p = &flaky{distant: p, start: func() error {
		if first {
			first = false
			m.heard(wire.ErrAway)
			return devices.ErrUnavailable
		}
		return nil
	}}
	u, err := m.UpdateImage(t.Context(), 5*time.Second)
	if err != nil || !u.GoesOn {
		t.Fatalf("%+v %v", u, err)
	}
	ticks(t, m, c, 3)
	if d := seen(t, m); d.ImageID != newer || d.State != devices.Running || m.ordered() != 0 {
		t.Fatalf("%+v, order %d", d, m.ordered())
	}
}

type flaky struct {
	*distant
	start func() error
}

func (p *flaky) Start(ctx context.Context, id string) error {
	if err := p.start(); err != nil {
		return err
	}
	return p.distant.Start(ctx, id)
}

func TestAnUpdateTheNextServerFinishedIsNotRunOnceMore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	k := dying(t)
	k.orders = filepath.Join(t.TempDir(), "order")
	k.m = k.server()
	if err := k.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	pulls := 0
	k.p.OnPullImage(func(context.Context, func(devices.Fetched)) error { pulls++; return nil })
	k.p.PublishImage(fake.DefaultImage, newer, true)
	k.kill(t, "started", func() error { _, err := k.m.UpdateImage(ctx, 5*time.Second); return err })
	if u, err := k.m.UpdateImage(ctx, 5*time.Second); err != nil || !u.GoesOn {
		t.Fatalf("the page that asks the next server: %+v %v", u, err)
	}
	k.p.PublishImage(fake.DefaultImage, "sha256:fake0003", true)
	k.boot(t)
	k.want(t, devices.Running, desiredRunning, newer)
	if pulls != 1 || k.m.ordered() != 0 {
		t.Fatalf("asked for the image %d times, order %d", pulls, k.m.ordered())
	}
}

func TestThePageIsToldThatAnUpdateGoesOnAfterARestart(t *testing.T) {
	t.Parallel()
	m, _, next := renewEnv(t)
	m.orders = filepath.Join(t.TempDir(), "order")
	done := updating(t.Context(), m)
	until(t, m, "downloading", renewing)
	m.ending.Store(true)
	next <- devices.ErrState
	if r := <-done; r.err != nil || !r.u.GoesOn || m.ordered() != 1 {
		t.Fatalf("%+v, order %d", r, m.ordered())
	}
}

func TestWorkThatIsCutOffEachTimeIsGivenUp(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	var told []error
	m.restored = func(_ context.Context, _ string, err error) { told = append(told, err) }
	id := mine(t, m)
	p.set(nil, wire.ErrUnknown, false)
	if err := m.RestoreSnapshot(t.Context(), id); !errors.Is(err, wire.ErrUnknown) || len(told) != 0 {
		t.Fatal(err, told)
	}
	ticks(t, m, c, 50)
	if len(told) != 1 || !errors.Is(told[0], ErrGivenUp) {
		t.Fatal(told)
	}
}

func TestARestoreThatWasRefusedIsNotDoneLater(t *testing.T) {
	t.Parallel()
	for _, refusal := range []error{wire.ErrProtocol, wire.ErrTerm, wire.ErrPlacement} {
		m, p, c := distantEnv(t, true)
		var told []error
		m.restored = func(_ context.Context, _ string, err error) { told = append(told, err) }
		id := mine(t, m)
		p.set(nil, refusal, false)
		if err := m.RestoreSnapshot(t.Context(), id); !errors.Is(err, refusal) {
			t.Fatal(err)
		}
		p.set(nil, nil, false)
		c.add(refusedWait)
		ticks(t, m, c, 3)
		if len(told) != 1 || !errors.Is(told[0], refusal) || seen(t, m).State != devices.Running {
			t.Fatalf("%v: %v, %+v", refusal, told, seen(t, m))
		}
	}
}

func mine(t *testing.T, m *Manager) (id string) {
	t.Helper()
	if err := m.Paused(t.Context(), WorkCopy, func() error {
		s, err := m.CreateSnapshot(t.Context(), "Mine")
		id = s.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAnUpdateAskedForWhileTheOneOfTheNightIsLeftComesAfterIt(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	ctx := t.Context()
	p.fake.PublishImage(fake.DefaultImage, newer, true)
	swap := &swapping{distant: p, at: func() { p.set(wire.ErrAway, wire.ErrAway, false) }}
	m.p = swap
	ch, err := m.ImagePending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.InstallImage(ctx, ch.To, 5*time.Second); !errors.Is(err, wire.ErrAway) || m.ordered() != 0 {
		t.Fatal(err, m.ordered())
	}
	if u, err := m.UpdateImage(ctx, 5*time.Second); err != nil || !u.GoesOn {
		t.Fatalf("%+v %v", u, err)
	}
	swap.at = nil
	p.set(nil, nil, false)
	ticks(t, m, c, 3)
	if d := seen(t, m); d.ImageID != newer || d.State != devices.Running || m.ordered() != 0 {
		t.Fatalf("%+v, order %d", d, m.ordered())
	}
}

func TestAHalfPhoneWhoseMachineIsAwayLosesNoTry(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	var told []error
	m.restored = func(_ context.Context, _ string, err error) { told = append(told, err) }
	id := mine(t, m)
	if err := errors.Join(m.halt(t.Context()), m.write(t.Context(), chore{Kind: choreRestore, Snapshot: id, Half: true, Tries: 1})); err != nil {
		t.Fatal(err)
	}
	p.set(nil, wire.ErrAway, false)
	ticks(t, m, c, 50)
	r, err := m.row(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if left, ok := leftover(r); !ok || !left.Half || left.Held || left.Tries != 1 || len(told) != 0 {
		t.Fatalf("%+v %v", left, told)
	}
	p.set(nil, nil, false)
	ticks(t, m, c, 3)
	if len(told) != 1 || told[0] != nil || seen(t, m).State != devices.Running {
		t.Fatal(told, seen(t, m))
	}
}

func TestPhoneAndMachineAreAwayTogether(t *testing.T) {
	t.Parallel()
	m, p, c := distantEnv(t, true)
	heard, away := c.now(), false
	m.line = func() (time.Time, bool) { return heard, away }
	if d := seen(t, m); d.Away != nil {
		t.Fatalf("%+v", d.Away)
	}
	away = true
	if d := seen(t, m); d.Away == nil || d.Away.Code != AwayLine || d.Away.Since != heard.Unix() || d.State != devices.Running {
		t.Fatalf("the machine is away and the phone is not: %+v", d)
	}
	p.set(wire.ErrAway, wire.ErrAway, false)
	ticks(t, m, c, 1)
	p.set(nil, nil, false)
	away = false
	ticks(t, m, c, 1)
	if d := seen(t, m); d.Away != nil {
		t.Fatalf("%+v", d.Away)
	}
}

func TestADeletionTheMachineRefusesLeavesThePhone(t *testing.T) {
	t.Parallel()
	for _, refusal := range []error{wire.ErrTerm, wire.ErrPlacement, wire.ErrProtocol} {
		m, p, _ := distantEnv(t, true)
		p.set(nil, refusal, false)
		if err := m.Remove(t.Context()); !errors.Is(err, ErrAway) {
			t.Fatal(refusal, err)
		}
		if r, err := m.row(t.Context()); err != nil || r.DataID == "" {
			t.Fatalf("%v: %+v %v", refusal, r, err)
		}
	}
}

func TestADeletedPhoneIsGoneAndStaysOff(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, p, c := distantEnv(t, true)
	p.set(wire.ErrAway, wire.ErrAway, false)
	ticks(t, m, c, 5)
	if err := m.Remove(ctx); !errors.Is(err, ErrAway) {
		t.Fatal(err)
	}
	p.set(nil, nil, false)
	ticks(t, m, c, 1)
	if err := m.q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{Maintenance: `{"kind":"restore","half":true,"held":true}`, ID: PhoneID}); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	ticks(t, m, c, 2)
	r, err := m.row(ctx)
	if err != nil || r.State != desiredStopped || r.DataID != "" || r.PeerUid.Valid || r.Maintenance != "" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := p.fake.Get(ctx, PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	if err := m.Remove(ctx); err != nil {
		t.Fatalf("a second time: %v", err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if d := seen(t, m); d.State != devices.Running {
		t.Fatalf("%+v", d)
	}
}
