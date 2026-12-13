package permpolicy_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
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
	q *db.Queries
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
	return &env{t: t, p: p, m: m, a: a, s: s, q: st.Q}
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
	yes := true
	access := []db.AppAccessChoicesRow{
		{Package: "com.example.a", Name: "exactAlarm", Value: "false"},
		{Package: "com.example.a", Name: "battery", Value: "restricted"},
		{Package: "com.example.a", Name: "battery2", Value: "restricted"},
		{Package: "com.example.a", Name: "hibernation", Value: "maybe"},
		{Package: "com.example.b", Name: "fullScreen", Value: "true"},
		{Package: "../evil", Name: "allFiles", Value: "true"},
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
			p := permpolicy.Desired(tc.s, tc.grants, choices, access)
			if p.Mode != tc.mode || !p.Valid() || len(p.Apps) != 1 || p.Apps["com.example.a"]["camera"] != "deny" || len(p.Apps["com.example.a"]) != 1 {
				t.Fatal(p)
			}
			a := p.Access["com.example.a"]
			if len(p.Access) != 2 || a.ExactAlarm == nil || *a.ExactAlarm || a.Battery != "restricted" || a.Hibernation != nil ||
				p.Access["com.example.b"].FullScreen == nil || *p.Access["com.example.b"].FullScreen != yes {
				t.Fatal(p.Access)
			}
			if !strings.HasPrefix(p.Version, "p1-") || p.Version != permpolicy.Desired(tc.s, tc.grants, choices, access).Version {
				t.Fatal("version not stable", p.Version)
			}
		})
	}
	a := permpolicy.Desired(srv, "default", nil, nil)
	b := permpolicy.Desired(srv, "default", choices[:1], nil)
	c := permpolicy.Desired(permpolicy.Server{GrantAll: true, Special: []string{"battery"}}, "default", nil, nil)
	d := permpolicy.Desired(srv, "default", nil, access[:1])
	if a.Version == b.Version || a.Version == c.Version || a.Version == d.Version {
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
	if err := e.a.Choose(ctx, id, "com.example.notes", "camera", "deny", nil); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	if n := e.sets(id); n != 2 || e.p.Device(id).State().Policy.Apps["com.example.notes"]["camera"] != "deny" {
		t.Fatal("choice", n)
	}
	if err := e.a.Choose(ctx, id, "com.example.notes", "camera", "default", nil); err != nil {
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
		if err := e.a.Choose(ctx, id, bad[0], bad[1], bad[2], nil); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}

func TestRepushesWhatTheDeviceLost(t *testing.T) {
	e := newEnv(t, true)
	ctx := t.Context()
	id := e.device()
	e.a.Scan(ctx)
	e.p.Device(id).Update(func(s *deviceapitest.State) { s.Policy = nil })
	e.a.Scan(ctx)
	if p := e.p.Device(id).State().Policy; p == nil || p.Mode != "all" {
		t.Fatal("not pushed to a connected device that lost its policy", p)
	}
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

func TestChoicesRollBackWhenTheDeviceFails(t *testing.T) {
	failed := errors.New("device failed")
	yes, no := true, false
	for _, tc := range []struct {
		name   string
		before func(*permpolicy.Applier, string) error
		choose func(*permpolicy.Applier, string, func() error) error
		call   error
		apps   map[string]string
		access deviceapi.AccessChoice
	}{
		{"new choice dropped", nil, func(a *permpolicy.Applier, id string, call func() error) error {
			return a.Choose(context.Background(), id, "com.example.a", "camera", "deny", call)
		}, failed, nil, deviceapi.AccessChoice{}},
		{"old choice restored", func(a *permpolicy.Applier, id string) error {
			return a.Choose(context.Background(), id, "com.example.a", "camera", "ask", nil)
		}, func(a *permpolicy.Applier, id string, call func() error) error {
			return a.Choose(context.Background(), id, "com.example.a", "camera", "default", call)
		}, failed, map[string]string{"camera": "ask"}, deviceapi.AccessChoice{}},
		{"choice kept", nil, func(a *permpolicy.Applier, id string, call func() error) error {
			return a.Choose(context.Background(), id, "com.example.a", "camera", "deny", call)
		}, nil, map[string]string{"camera": "deny"}, deviceapi.AccessChoice{}},
		{"access restored", func(a *permpolicy.Applier, id string) error {
			return a.ChooseAccess(context.Background(), id, "com.example.a", deviceapi.AppAccessSet{ExactAlarm: &yes}, nil)
		}, func(a *permpolicy.Applier, id string, call func() error) error {
			return a.ChooseAccess(context.Background(), id, "com.example.a", deviceapi.AppAccessSet{ExactAlarm: &no, Battery: "restricted"}, call)
		}, failed, nil, deviceapi.AccessChoice{ExactAlarm: &yes}},
		{"access kept", nil, func(a *permpolicy.Applier, id string, call func() error) error {
			return a.ChooseAccess(context.Background(), id, "com.example.a", deviceapi.AppAccessSet{Hibernation: &yes, Battery: "restricted", Overlay: &yes}, call)
		}, nil, nil, deviceapi.AccessChoice{Hibernation: &yes, Battery: "restricted"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, true)
			id := e.device()
			if tc.before != nil {
				if err := tc.before(e.a, id); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			err := tc.choose(e.a, id, func() error {
				calls++
				return tc.call
			})
			if !errors.Is(err, tc.call) || calls != 1 {
				t.Fatal(err, calls)
			}
			p, err := e.a.Policy(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Apps["com.example.a"]; len(got) != len(tc.apps) || len(tc.apps) > 0 && got["camera"] != tc.apps["camera"] {
				t.Fatal("apps", got)
			}
			got, _ := json.Marshal(p.Access["com.example.a"])
			want, _ := json.Marshal(tc.access)
			if string(got) != string(want) {
				t.Fatalf("access %s, want %s", got, want)
			}
		})
	}
}

func TestServerOnlyAccessChoices(t *testing.T) {
	e := newEnv(t, true)
	id := e.device()
	yes, no := true, false
	set := deviceapi.AppAccessSet{InstallUnknown: &yes, OpenLinks: &no, Links: &no, Overlay: &yes}
	if err := e.a.ChooseAccess(t.Context(), id, "com.example.a", set, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := e.q.AppAccessChoicesOf(t.Context(), db.AppAccessChoicesOfParams{DeviceID: id, Package: "com.example.a"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.Name] = r.Value
	}
	if want := map[string]string{"installUnknown": "true", "openLinks": "false", "links": "false"}; !maps.Equal(got, want) {
		t.Fatalf("choices %v, want %v", got, want)
	}
	p, err := e.a.Policy(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Access["com.example.a"]; ok {
		t.Fatalf("server-only choices reached the device policy: %+v", p.Access)
	}
}
