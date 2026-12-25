package fleet

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

type faulty struct {
	*fake.Provider
	start error
	fault devices.Fault
	err   error
}

func (p *faulty) Start(ctx context.Context, id string) error {
	if p.start != nil {
		return p.start
	}
	return p.Provider.Start(ctx, id)
}

func (p *faulty) Fault(context.Context, string) (devices.Fault, error) { return p.fault, p.err }

func TestThePhoneSaysWhyItIsNotUp(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		start  error
		fault  devices.Fault
		err    error
		code   string
		reason string
	}{
		"no binder":       {start: devices.ErrHost, code: "host"},
		"no engine":       {start: devices.ErrUnavailable, err: devices.ErrUnavailable, code: "engine"},
		"no container":    {start: devices.ErrUnavailable, err: devices.ErrNotFound, code: "engine"},
		"refused":         {start: devices.ErrUnavailable, fault: devices.Fault{Refused: "no such device"}, code: "refused", reason: "no such device"},
		"memory ran out":  {fault: devices.Fault{Exit: 137, Memory: true}, code: "memory"},
		"ended by itself": {fault: devices.Fault{Exit: 129, Lines: []string{"init: gone"}}, code: "exited"},
		"no answer":       {fault: devices.Fault{Running: true}, code: "silent"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			st, err := store.Open(ctx, ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			p := &faulty{Provider: fake.New(time.Now), start: tc.start, fault: tc.fault, err: tc.err}
			t.Cleanup(func() { _ = p.Close() })
			m := New(Options{Provider: p, Queries: st.Q})
			t.Cleanup(func() { _ = m.Close() })
			if f, err := m.Fault(ctx); err != nil || f.Code != "" || f.Say() != "" {
				t.Fatalf("a phone that is off: %+v %v", f, err)
			}
			if _, err := m.EnsurePhone(ctx); err != nil {
				t.Fatal(err)
			}
			if err := m.setDesired(ctx, desiredRunning); err != nil {
				t.Fatal(err)
			}
			if err := m.power(ctx); !errors.Is(err, tc.start) {
				t.Fatal(err)
			}
			m.drop(PhoneID)
			m.resumed.Store(true)
			f, err := m.Fault(ctx)
			if err != nil || f.Code != tc.code || f.Reason != tc.reason || f.Say() == "" || !slices.Equal(f.Lines, tc.fault.Lines) || f.Lines == nil {
				t.Fatalf("%+v %v", f, err)
			}
			if tc.code == "exited" && f.Exit != 129 {
				t.Fatalf("%+v", f)
			}
		})
	}
}

func TestAPhoneThatIsAboutToStartHasNoFault(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	p := &faulty{Provider: e.p, fault: devices.Fault{Exit: 137, Memory: true}}
	e.m.p = p
	if _, err := e.m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(e.m.setDesired(ctx, desiredRunning), e.m.ensureContainer(ctx)); err != nil {
		t.Fatal(err)
	}
	if f, err := e.m.Fault(ctx); err != nil || f.Code != "" {
		t.Fatalf("a container that was not started yet: %+v %v", f, err)
	}
	p.start = devices.ErrUnavailable
	if e.m.power(ctx) == nil {
		t.Fatal("it starts")
	}
	if f, err := e.m.Fault(ctx); err != nil || f.Code == "" {
		t.Fatalf("a start that failed has no reason: %+v %v", f, err)
	}
}

func TestADownloadThatFailedIsTheReasonAtOnce(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{"failed": "download", "space": "space"} {
		e := newEnv(t)
		e.m.p = &faulty{Provider: e.p, err: devices.ErrNotFound}
		if _, err := e.m.EnsurePhone(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := e.m.setDesired(t.Context(), desiredRunning); err != nil {
			t.Fatal(err)
		}
		e.m.download = &PhoneDownload{State: DownloadFailed, Code: code}
		if f, err := e.m.Fault(t.Context()); err != nil || f.Code != want {
			t.Fatalf("%s: %+v %v", code, f, err)
		}
	}
}

// slow looks at the fault while the phone is made of an image that has just arrived.
type slow struct {
	*fake.Provider
	look func()
}

func (p *slow) Create(ctx context.Context, spec devices.Spec) (devices.Device, error) {
	p.look()
	return p.Provider.Create(ctx, spec)
}

func (p *slow) Fault(context.Context, string) (devices.Fault, error) {
	return devices.Fault{}, devices.ErrNotFound
}

func TestADownloadThatArrivedIsNoFault(t *testing.T) {
	t.Parallel()
	for old, want := range map[error]string{devices.ErrDownload: "", devices.ErrDiskFull: "", devices.ErrHost: "host"} {
		e := newEnv(t)
		looked := false
		e.m.p = &slow{Provider: e.p, look: func() {
			looked = true
			if f, err := e.m.Fault(t.Context()); err != nil || f.Code != want {
				t.Errorf("after %v: %+v %v", old, f, err)
			}
		}}
		if _, err := e.m.EnsurePhone(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := e.m.setDesired(t.Context(), desiredRunning); err != nil {
			t.Fatal(err)
		}
		_ = e.m.started(old)
		if err := e.m.ensureContainer(t.Context()); err != nil || !looked {
			t.Fatal(looked, err)
		}
	}
}

func TestAPhoneThatIsUpHasNoFault(t *testing.T) {
	m, _, _, _ := halfEnv(t)
	c, err := m.conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.waitConnected(t.Context()); err != nil {
		t.Fatal(err)
	}
	for !m.Ready() && t.Context().Err() == nil {
		time.Sleep(5 * time.Millisecond)
	}
	if f, err := m.Fault(t.Context()); err != nil || f.Code != "" {
		t.Fatalf("%+v %v", f, err)
	}
}

type hanging struct{ *fake.Provider }

func (hanging) Fault(ctx context.Context, _ string) (devices.Fault, error) {
	<-ctx.Done()
	return devices.Fault{}, ctx.Err()
}

func TestAnEngineThatHangsIsTheReason(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := hanging{fake.New(time.Now)}
	t.Cleanup(func() { _ = p.Close() })
	m := New(Options{Provider: p, Queries: st.Q})
	t.Cleanup(func() { _ = m.Close() })
	m.faultWait = time.Millisecond
	if _, err := m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.setDesired(ctx, desiredRunning); err != nil {
		t.Fatal(err)
	}
	if f, err := m.Fault(ctx); err != nil || f.Code != "engine" {
		t.Fatalf("%+v %v", f, err)
	}
}
