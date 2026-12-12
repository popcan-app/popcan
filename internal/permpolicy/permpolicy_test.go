package permpolicy_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/permpolicy"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type settings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *settings) Get(_ context.Context, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key]
}

func (s *settings) set(key, v string) {
	s.mu.Lock()
	s.m[key] = v
	s.mu.Unlock()
}

type env struct {
	t *testing.T
	p *fake.Provider
	m *fleet.Manager
	a *permpolicy.Applier
	s *settings
}

func newEnv(t *testing.T, policy bool) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, deviceapi.FeatureAppPermissions)
		if policy {
			s.Features = append(s.Features, deviceapi.FeaturePermissionPolicy)
		}
		return s
	})
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q})
	s := &settings{m: map[string]string{permpolicy.KeyGrantAll: "true", permpolicy.KeyGrantSpecial: "exactAlarm,noHibernation,battery"}}
	a := permpolicy.New(permpolicy.Options{Fleet: m, Settings: s, Store: st.Q})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	return &env{t: t, p: p, m: m, a: a, s: s}
}

func (e *env) device() string {
	e.t.Helper()
	ctx := e.t.Context()
	d, err := e.m.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		e.t.Fatal(err)
	}
	e.start(d.ID)
	return d.ID
}

func (e *env) start(id string) {
	e.t.Helper()
	if err := e.m.Start(e.t.Context(), id); err != nil {
		e.t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := e.m.Get(e.t.Context(), id)
		if err == nil && got.Connected {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatal("not connected")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *env) sets(id string) int { return e.p.Device(id).State().PolicySets }

func TestDesired(t *testing.T) {
	srv := permpolicy.Server{GrantAll: true, Special: []string{"battery"}, Exclude: []string{"sms"}}
	choices := []db.AppPermissionChoicesRow{
		{Package: "com.example.a", Grp: "camera", Level: "deny"},
		{Package: "../evil", Grp: "camera", Level: "deny"},
		{Package: "com.example.a", Grp: "body", Level: "deny"},
		{Package: "com.example.a", Grp: "mic", Level: "root"},
	}
	for _, tc := range []struct {
		name   string
		s      permpolicy.Server
		grants string
		mode   string
	}{
		{"server on", srv, "default", "all"},
		{"server off", permpolicy.Server{}, "default", "off"},
		{"device all", permpolicy.Server{}, "all", "all"},
		{"device off", srv, "off", "off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := permpolicy.Desired(tc.s, tc.grants, choices)
			if p.Mode != tc.mode || !p.Valid() || len(p.Apps) != 1 || p.Apps["com.example.a"]["camera"] != "deny" || len(p.Apps["com.example.a"]) != 1 {
				t.Fatal(p)
			}
			if !strings.HasPrefix(p.Version, "p1-") || p.Version != permpolicy.Desired(tc.s, tc.grants, choices).Version {
				t.Fatal("version not stable", p.Version)
			}
		})
	}
	a := permpolicy.Desired(srv, "default", nil)
	b := permpolicy.Desired(srv, "default", choices[:1])
	c := permpolicy.Desired(permpolicy.Server{GrantAll: true, Special: []string{"battery"}}, "default", nil)
	if a.Version == b.Version || a.Version == c.Version {
		t.Fatal("version ignores a change")
	}
}

func TestList(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"battery,exactAlarm", "battery,exactAlarm"},
		{" exactAlarm , battery,battery", "battery,exactAlarm"},
		{"overlay,,battery", "battery"},
		{"", ""},
	} {
		if got := strings.Join(permpolicy.List(tc.in, deviceapi.PermissionSpecials), ","); got != tc.want {
			t.Errorf("%q: %q", tc.in, got)
		}
	}
}

func TestPushesOnceAndAfterChanges(t *testing.T) {
	e := newEnv(t, true)
	ctx := t.Context()
	id := e.device()
	e.a.Scan(ctx)
	if n := e.sets(id); n != 1 {
		t.Fatal("first scan", n)
	}
	pol := e.p.Device(id).State().Policy
	if pol.Mode != "all" || strings.Join(pol.Special, ",") != "battery,exactAlarm,noHibernation" {
		t.Fatal(pol)
	}
	e.a.Scan(ctx)
	e.a.Scan(ctx)
	if n := e.sets(id); n != 1 {
		t.Fatal("unchanged policy pushed again", n)
	}
	if err := e.a.Choose(ctx, id, "com.example.notes", "camera", "deny"); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	if n := e.sets(id); n != 2 || e.p.Device(id).State().Policy.Apps["com.example.notes"]["camera"] != "deny" {
		t.Fatal("choice", n)
	}
	if err := e.a.Choose(ctx, id, "com.example.notes", "camera", "default"); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	if len(e.p.Device(id).State().Policy.Apps) != 0 {
		t.Fatal("default kept the choice")
	}
	e.s.set(permpolicy.KeyGrantAll, "false")
	e.a.Scan(ctx)
	if e.p.Device(id).State().Policy.Mode != "off" {
		t.Fatal("setting ignored")
	}
	off := "all"
	if _, err := e.m.SetPrefs(ctx, id, fleet.PrefsPatch{Grants: &off}); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	if e.p.Device(id).State().Policy.Mode != "all" {
		t.Fatal("device override ignored")
	}
	for _, bad := range [][3]string{{"../x", "camera", "deny"}, {"com.example.a", "body", "deny"}, {"com.example.a", "camera", "root"}} {
		if err := e.a.Choose(ctx, id, bad[0], bad[1], bad[2]); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}

func TestRepushesAfterReconnect(t *testing.T) {
	e := newEnv(t, true)
	ctx := t.Context()
	id := e.device()
	e.a.Scan(ctx)
	if err := e.m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	e.start(id)
	e.p.Device(id).Update(func(s *deviceapitest.State) { s.Policy = nil })
	e.a.Scan(ctx)
	if p := e.p.Device(id).State().Policy; p == nil || p.Mode != "all" {
		t.Fatal("not pushed after a reconnect", p)
	}
	before := e.sets(id)
	if err := e.m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	e.start(id)
	e.a.Scan(ctx)
	if n := e.sets(id); n != before {
		t.Fatal("same version pushed again after a reconnect", n, before)
	}
}

func TestSkipsImagesWithoutPolicy(t *testing.T) {
	e := newEnv(t, false)
	ctx := t.Context()
	id := e.device()
	e.a.Scan(ctx)
	if changed, err := e.a.Apply(ctx, id); err != nil || changed {
		t.Fatal(changed, err)
	}
	for _, c := range e.p.Device(id).Calls() {
		if strings.HasPrefix(c, "permissions.") {
			t.Fatal("called", c)
		}
	}
}

func TestRunReactsToKicks(t *testing.T) {
	e := newEnv(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	id := e.device()
	done := make(chan struct{})
	go func() {
		e.a.Run(ctx, time.Hour)
		close(done)
	}()
	wait := func(n int) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for e.sets(id) < n {
			if time.Now().After(deadline) {
				t.Fatal("no push", n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait(1)
	e.s.set(permpolicy.KeyGrantExclude, "sms")
	e.a.Setting(permpolicy.KeyGrantExclude, "sms")
	wait(2)
	if got := e.p.Device(id).State().Policy.Exclude; len(got) != 1 || got[0] != "sms" {
		t.Fatal(got)
	}
	cancel()
	<-done
}
