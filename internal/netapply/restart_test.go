package netapply_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
)

func (f *fakeFleet) set(change func(*fakeDevice)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.dev)
}

func TestThePlanComesBackAfterAPhoneRestart(t *testing.T) {
	for _, c := range []struct {
		name  string
		event bool
		stuck time.Duration
		warns bool
	}{
		{"the phone says when it is ready", true, 15 * time.Second, false},
		{"no event comes", false, 15 * time.Second, false},
		{"it never gets ready in time", false, 5 * time.Minute, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
				var log bytes.Buffer
				e.o.Now, e.o.Log = nil, slog.New(slog.NewTextHandler(&log, nil))
				e.choose(t, "com.example.tv", e.exit(t))
				a := netapply.New(e.o)
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				go func() { a.Run(ctx); close(done) }()
				defer func() { cancel(); <-done; synctest.Wait() }()
				time.Sleep(10 * time.Second)
				synctest.Wait()
				if e.sc.count() == 0 {
					t.Fatal("not applied at first")
				}
				e.fleet.set(func(d *fakeDevice) {
					close(d.events)
					d.events, d.connected = make(chan deviceapi.Event, 8), false
				})
				time.Sleep(10 * time.Second)
				before := e.sc.count()
				up := time.Now().Add(c.stuck)
				e.srv().Handle("net.routes.set", func(*deviceapitest.Call) (any, error) {
					if time.Now().Before(up) {
						return nil, &deviceapi.Error{Code: "internal"}
					}
					return map[string]any{}, nil
				})
				e.fleet.set(func(d *fakeDevice) { d.connected, d.starting = true, true })
				time.Sleep(c.stuck)
				if early := e.sc.count(); early == before {
					t.Fatal("the plan was not tried while the phone started")
				}
				e.fleet.set(func(d *fakeDevice) { d.starting = false })
				if c.event {
					e.fleet.dev.events <- deviceapi.Event{Name: deviceapi.EventDeviceReady, Data: []byte(`{}`)}
				}
				time.Sleep(netapply.RetryMax + netapply.ScanEvery)
				synctest.Wait()
				if st, err := a.Status(ctx); err != nil || st.Error != "" {
					t.Fatalf("%+v %v", st, err)
				}
				if warned := strings.Contains(log.String(), "network plan not applied"); warned != c.warns {
					t.Fatalf("warned %v\n%s", warned, log.String())
				}
			})
		})
	}
}

func TestAFailureOfAReadyPhoneIsAWarning(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
	var log bytes.Buffer
	e.o.Log = slog.New(slog.NewTextHandler(&log, nil))
	e.srv().Handle("net.uids", refused)
	if err := netapply.New(e.o).Apply(t.Context()); err == nil || !strings.Contains(log.String(), "code=net.uids:internal") {
		t.Fatalf("%v %s", err, log.String())
	}
}

func TestAPhoneThatGoesAwayMeanwhileIsNoWarning(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
	var log bytes.Buffer
	e.o.Log = slog.New(slog.NewTextHandler(&log, nil))
	e.srv().Handle("net.uids", func(*deviceapitest.Call) (any, error) {
		e.fleet.set(func(d *fakeDevice) { d.connected = false })
		return nil, &deviceapi.Error{Code: "internal"}
	})
	if err := netapply.New(e.o).Apply(t.Context()); err == nil || strings.Contains(log.String(), "not applied") {
		t.Fatalf("%v %s", err, log.String())
	}
}

type refusingSidecar struct {
	*fakeSidecar
	refuse *atomic.Bool
}

func (s refusingSidecar) NetState(ctx context.Context) (netplan.State, error) {
	if s.refuse.Load() {
		return netplan.State{}, errors.New("connection refused")
	}
	return s.fakeSidecar.NetState(ctx)
}

func TestASidecarThatIsBeingReplacedIsNoWarning(t *testing.T) {
	for _, c := range []struct {
		name             string
		replacing, warns bool
		back             bool
	}{
		{"it is replaced", true, false, true},
		{"it does not come back", true, true, false},
		{"it fails by itself", false, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
				var log bytes.Buffer
				refuse := &atomic.Bool{}
				refuse.Store(true)
				e.o.Now, e.o.Log = nil, slog.New(slog.NewTextHandler(&log, nil))
				e.o.Sidecar = func(context.Context) (netplan.Client, error) { return refusingSidecar{e.sc, refuse}, nil }
				e.fleet.set(func(d *fakeDevice) { d.replacing = c.replacing })
				a := netapply.New(e.o)
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				go func() { a.Run(ctx); close(done) }()
				defer func() { cancel(); <-done; synctest.Wait() }()
				time.Sleep(2 * time.Second)
				e.fleet.set(func(d *fakeDevice) { d.replacing = false })
				refuse.Store(!c.back)
				time.Sleep(netapply.RetryMax + netapply.ScanEvery)
				synctest.Wait()
				st, err := a.Status(ctx)
				if err != nil || (st.Error == "") != c.back {
					t.Fatalf("%+v %v", st, err)
				}
				if warned := strings.Contains(log.String(), "network plan not applied"); warned != c.warns {
					t.Fatalf("warned %v\n%s", warned, log.String())
				}
			})
		})
	}
}

func TestAnotherFailureWhileTheSidecarIsReplacedIsAWarning(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
	var log bytes.Buffer
	e.o.Log = slog.New(slog.NewTextHandler(&log, nil))
	e.fleet.set(func(d *fakeDevice) { d.replacing = true })
	e.srv().Handle("net.uids", refused)
	if err := netapply.New(e.o).Apply(t.Context()); err == nil || !strings.Contains(log.String(), "code=net.uids:internal") {
		t.Fatalf("%v %s", err, log.String())
	}
}
