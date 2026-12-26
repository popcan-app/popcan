package fleet

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store/db"
)

const pinWait = 5 * time.Second

func (e *env) helperGets(uid uint32) {
	e.p.SetInitial(func() deviceapitest.State {
		st := deviceapitest.Default()
		st.UID, st.SocketUID = &uid, &uid
		return st
	})
}

func (e *env) pin(t *testing.T) int64 {
	t.Helper()
	r, err := e.st.Q.GetDevice(t.Context(), PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if !r.PeerUid.Valid {
		return 0
	}
	return r.PeerUid.Int64
}

func (e *env) comesUp(t *testing.T, uid int64) {
	t.Helper()
	if err := e.m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(pinWait); !e.m.Ready() || e.pin(t) != uid; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("ready %v, pinned %d, want %d", e.m.Ready(), e.pin(t), uid)
		}
	}
}

func TestANewPhoneMayGiveTheHelperAnotherNumber(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.helperGets(10028)
	e.comesUp(t, 10028)
	e.p.Lose(PhoneID, true)
	e.helperGets(10030)
	e.comesUp(t, 10030)
}

func TestAPhoneOfAnotherServersBackupComesUp(t *testing.T) {
	t.Parallel()
	for name, made := range map[string]bool{"no phone here yet": false, "a phone here that never answered": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.helperGets(10030)
			r, err := e.m.EnsurePhone(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if made {
				if err := e.m.ensureContainer(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.st.Q.SetDeviceContainer(t.Context(), db.SetDeviceContainerParams{Identity: "{}", SidecarToken: r.SidecarToken, PeerUid: sql.NullInt64{Int64: 10028, Valid: true}, DataID: "dthere", ID: PhoneID}); err != nil {
				t.Fatal(err)
			}
			e.comesUp(t, 10030)
		})
	}
}

func TestTheSameDataKeepsThePinnedNumber(t *testing.T) {
	t.Parallel()
	impostor := uint32(10099)
	for name, again := range map[string]func(*env, context.Context) error{
		"restart":     func(e *env, ctx context.Context) error { return e.m.Restart(ctx) },
		"off and on":  func(e *env, ctx context.Context) error { return errors.Join(e.m.Stop(ctx), e.m.Start(ctx)) },
		"a container": func(e *env, ctx context.Context) error { e.p.Lose(PhoneID, false); return e.m.Start(ctx) },
		"a new image": func(e *env, ctx context.Context) error {
			e.p.PublishImage(fake.DefaultImage, "sha256:fake0002", true)
			_, err := e.m.UpdateImage(ctx, 50*time.Millisecond)
			if errors.Is(err, ErrUpdateFailed) {
				return nil
			}
			return err
		},
		"a new server": func(e *env, _ context.Context) error {
			e.m.drop(PhoneID)
			e.m = New(Options{Provider: e.p, Queries: e.st.Q})
			e.m.refresh(context.Background(), PhoneID)
			return nil
		},
		"a copy and back": func(e *env, ctx context.Context) error {
			if err := e.m.Stop(ctx); err != nil {
				return err
			}
			s, err := e.m.CreateSnapshot(ctx, "Mine")
			return errors.Join(err, e.m.RestoreSnapshot(ctx, s.ID), e.m.Start(ctx))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			e := newEnv(t)
			e.helperGets(10028)
			e.comesUp(t, 10028)
			e.p.Device(PhoneID).Update(func(s *deviceapitest.State) { s.UID, s.SocketUID = &impostor, &impostor })
			if err := again(e, ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = e.m.Close() })
			e.m.refresh(ctx, PhoneID)
			c, err := e.m.conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.sidecar().Dial(ctx); !errors.Is(err, sidecar.ErrPeer) {
				t.Fatalf("another process answers for the helper app: %v", err)
			}
			if got := e.pin(t); got != 10028 {
				t.Fatalf("pinned %d", got)
			}
		})
	}
}

func TestACopyBringsTheNumberOfItsData(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.helperGets(10028)
	e.comesUp(t, 10028)
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := e.m.CreateSnapshot(ctx, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	e.p.Lose(PhoneID, true)
	e.helperGets(10030)
	e.comesUp(t, 10030)
	if err := errors.Join(e.m.Stop(ctx), e.m.RestoreSnapshot(ctx, s.ID)); err != nil {
		t.Fatal(err)
	}
	if got := e.pin(t); got != 10028 {
		t.Fatalf("pinned %d before the copy starts", got)
	}
	e.comesUp(t, 10028)
	if err := e.m.RestoreSnapshot(ctx, "nosuch"); !errors.Is(err, devices.ErrNotFound) || e.pin(t) != 10028 {
		t.Fatalf("a restore that failed: %v, pinned %d", err, e.pin(t))
	}
}

// late gives the manager a connection of a look at the phone that began before the restore.
type late struct {
	*fake.Provider
	look func()
}

func (p *late) RestoreSnapshot(ctx context.Context, id, snap string) error {
	p.look()
	return p.Provider.RestoreSnapshot(ctx, id, snap)
}

func TestARestoreLeavesNoConnectionWithTheOldNumber(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.helperGets(10028)
	e.comesUp(t, 10028)
	d, err := e.p.Get(ctx, PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := e.m.CreateSnapshot(ctx, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	e.m.p = &late{Provider: e.p, look: func() { e.m.ensure(ctx, PhoneID, d) }}
	if err := e.m.RestoreSnapshot(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	e.m.mu.Lock()
	defer e.m.mu.Unlock()
	if len(e.m.conns) != 0 {
		t.Fatal("a connection from before the restore is still there")
	}
}

func TestARestoreFinishedByTheNextServerBringsTheNumber(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.helperGets(10028)
	e.comesUp(t, 10028)
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := e.m.CreateSnapshot(ctx, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	e.p.Lose(PhoneID, true)
	e.helperGets(10030)
	e.comesUp(t, 10030)
	if err := errors.Join(e.m.Stop(ctx), e.m.write(ctx, chore{Kind: choreRestore, Snapshot: s.ID}), e.p.RestoreSnapshot(ctx, PhoneID, s.ID)); err != nil {
		t.Fatal(err)
	}
	next := New(Options{Provider: e.p, Queries: e.st.Q})
	t.Cleanup(func() { _ = next.Close() })
	if err := next.finish(ctx); err != nil || e.pin(t) != 10028 {
		t.Fatalf("pinned %d: %v", e.pin(t), err)
	}
}

type nameless struct{ *fake.Provider }

func (nameless) DataID(context.Context, string) (string, error) { return "", devices.ErrUnavailable }

func TestWithoutTheNameOfTheDataThePinStays(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.helperGets(10028)
	e.comesUp(t, 10028)
	dialed := false
	m := New(Options{Provider: nameless{e.p}, Queries: e.st.Q, Dial: func(endpoint, token string) (*sidecar.Client, error) {
		dialed = true
		return sidecar.NewClient(endpoint, token, nil)
	}})
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Do(ctx, func(*deviceapi.Client) error { return nil }); !errors.Is(err, ErrNotRunning) || dialed || e.pin(t) != 10028 {
		t.Fatalf("%v, dialed %v, pinned %d", err, dialed, e.pin(t))
	}
}

func TestListsOfOtherDataAreForgotten(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.comesUp(t, 10026)
	listed := func() int64 {
		t.Helper()
		r, err := e.st.Q.ContactSyncDeviceGet(ctx, PhoneID)
		if err != nil {
			t.Fatal(err)
		}
		return r.Listed
	}
	if err := errors.Join(
		e.st.Q.ContactSyncDeviceEnsure(ctx, PhoneID),
		e.st.Q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Listed: 1, Device: PhoneID}),
		e.st.Q.PutDevicePackage(ctx, db.PutDevicePackageParams{Device: PhoneID, Package: "com.example.shop", Signers: "[]", SeenAt: 1}),
		e.st.Q.NotificationSeenPut(ctx, db.NotificationSeenPutParams{DeviceID: PhoneID, Key: "k", Hash: []byte("h"), SeenAt: 1}),
		e.m.Restart(ctx),
	); err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		t.Helper()
		apps, err := e.st.Q.HasDevicePackages(ctx, PhoneID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.st.Q.NotificationSeen(ctx, db.NotificationSeenParams{DeviceID: PhoneID, Key: "k"})
		if apps != 0 != (err == nil) {
			t.Fatal("only one of the lists is there", err)
		}
		return apps != 0
	}
	if !has() || listed() != 1 {
		t.Fatal("a restart forgets what the phone has")
	}
	e.p.Lose(PhoneID, true)
	e.comesUp(t, 10026)
	if has() || listed() != 0 {
		t.Fatal("a new phone counts as holding what the old one had")
	}
}

type apart struct {
	*fake.Provider
	joined atomic.Bool
}

func (p *apart) Reach(context.Context) error { p.joined.Store(true); return nil }

func TestTheServerJoinsThePhonesNetworkBeforeItConnects(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.comesUp(t, 10026)
	p := &apart{Provider: e.p}
	early := false
	m := New(Options{Provider: p, Queries: e.st.Q, Dial: func(endpoint, token string) (*sidecar.Client, error) {
		early = early || !p.joined.Load()
		return sidecar.NewClient(endpoint, token, nil)
	}})
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Do(t.Context(), func(*deviceapi.Client) error { return nil }); err != nil || early || !p.joined.Load() {
		t.Fatalf("connected before it joined: %v %v", early, err)
	}
}

func TestACopyFromAnotherProcessorFitsThisOne(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.f.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	s, err := w.f.CreateSnapshot(t.Context(), "of another server")
	if err != nil {
		t.Fatal(err)
	}
	w.sides[""].OnFit(func(phonefit.Job) (phonefit.Report, error) {
		return phonefit.Report{Was: "arm64", Changed: true, Apps: []phonefit.App{{Package: "org.example.game", Fate: phonefit.Off}}}, nil
	})
	if err := w.f.RestoreSnapshot(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.sides[""].Fits(); len(got) != 2 || !got[0].Look || got[1].Look || got[1].Arch != "amd64" {
		t.Fatalf("%+v", got)
	}
	w.sides[""].OnFit(func(j phonefit.Job) (phonefit.Report, error) {
		if j.Look {
			return phonefit.Report{}, devices.ErrUnavailable
		}
		return phonefit.Report{}, errors.New("cut")
	})
	if err := w.f.RestoreSnapshot(t.Context(), s.ID); err != nil {
		t.Fatal("a look that did not work broke a restore:", err)
	}
	w.sides[""].OnFit(func(j phonefit.Job) (phonefit.Report, error) {
		if j.Look {
			return phonefit.Report{Changed: true}, nil
		}
		return phonefit.Report{}, devices.ErrUnavailable
	})
	if err := w.f.RestoreSnapshot(t.Context(), s.ID); !errors.Is(err, ErrHalf) {
		t.Fatal("data that does not fit counts as whole:", err)
	}
}
