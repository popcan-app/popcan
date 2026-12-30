package npmget_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/npmget"
)

func young(v *version) { v.age = time.Hour }

func closing(e env, versions ...string) *npmget.Service {
	return npmget.New(npmget.Options{
		Dir: e.dir, Q: e.q, Bundler: e.b, Client: e.reg.srv.Client(), Now: func() time.Time { return now },
		Registry: func(context.Context) string { return e.reg.srv.URL },
		Closes:   func(_ context.Context, name, v string) bool { return slices.Contains(versions, name+"@"+v) },
	})
}

func TestAVersionThatClosesAHoleMayBeYoung(t *testing.T) {
	t.Parallel()
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", map[string]string{"b": "^1"})
	e.reg.add("a", "1.0.1", map[string]string{"b": "^1"}, young)
	e.reg.add("b", "1.0.0", nil)
	e.reg.add("b", "1.0.1", nil, young)
	e.reg.add("b", "1.0.2", nil, young)
	svc := closing(e, "a@1.0.1", "b@1.0.1")
	got, err := svc.Get(t.Context(), npmget.Pins{"a": "1.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a@1.0.1", "b@1.0.1"}; !slices.Equal(got.Lock.Versions(), want) {
		t.Fatalf("got %v, want %v", got.Lock.Versions(), want)
	}
	if _, err := svc.Get(t.Context(), npmget.Pins{"b": "1.0.2"}); !errors.Is(err, npmget.ErrYoung) {
		t.Fatalf("a young version that closes nothing: %v", err)
	}
}

func TestAClosingVersionMeetsEveryOtherGuard(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*version)
		want   error
	}{
		"script":  {func(v *version) { v.manifest["scripts"] = map[string]string{"postinstall": "x"} }, npmget.ErrScripts},
		"licence": {func(v *version) { v.manifest["license"] = "GPL-3.0-only" }, npmget.ErrLicence},
		"tamper":  {func(v *version) { v.tamper = true }, npmget.ErrIntegrity},
	} {
		e := newEnv(t, 0)
		e.reg.add("a", "1.0.1", nil, young, c.change)
		if _, err := closing(e, "a@1.0.1").Get(t.Context(), npmget.Pins{"a": "1.0.1"}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLockedAsksNobody(t *testing.T) {
	t.Parallel()
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", map[string]string{"b": "^1"})
	e.reg.add("b", "1.2.0", nil)
	pins := npmget.Pins{"a": "1.0.0"}
	if _, found, err := e.svc.Locked(t.Context(), pins); found || err != nil {
		t.Fatalf("a lock nobody made: %v %v", found, err)
	}
	if _, err := e.svc.Get(t.Context(), pins); err != nil {
		t.Fatal(err)
	}
	e.reg.taken()
	lock, found, err := e.svc.Locked(t.Context(), pins)
	if err != nil || !found || !slices.Equal(lock.Versions(), []string{"a@1.0.0", "b@1.2.0"}) {
		t.Fatalf("%v %v %v", lock.Versions(), found, err)
	}
	if hits := e.reg.taken(); len(hits) != 0 {
		t.Fatalf("asked %v", hits)
	}
}
