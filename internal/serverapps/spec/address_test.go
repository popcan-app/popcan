package spec_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestATextWithTheAddressOfTheApp(t *testing.T) {
	t.Parallel()
	p := demo()
	if p.HoldsAddress() {
		t.Error("an address nobody named")
	}
	p.Services[0].Env[0].Value = spec.Text{{Address: spec.AddressWhole}, {Text: "/login"}}
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	back, err := spec.Decode(b)
	if err != nil || !back.HoldsAddress() {
		t.Fatal(err)
	}
	v := back.Services[0].Env[0].Value
	if _, plain := v.Plain(); plain || v.String() != "[address:whole]/login" {
		t.Error(v)
	}
	if got := spec.Diff(demo(), p); len(got) != 1 || got[0].What != spec.Variables {
		t.Error(got)
	}
	for _, bad := range []string{`[{"address":"other"}]`, `[{"text":"a","address":"host"}]`, `[{"secret":"a","address":"host"}]`} {
		if _, err := spec.Decode([]byte(`{"app":"a","services":[{"command":[` + bad + `]}]}`)); !errors.Is(err, spec.ErrPlan) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestTheRoomOfAnAppThatReservesMemory(t *testing.T) {
	t.Parallel()
	const mb = int64(1) << 20
	for _, c := range []struct {
		limits spec.Limits
		want   int64
	}{
		{spec.Limits{Memory: 6144 * mb, MemoryFrom: spec.MemoryHint, Reserved: 3072 * mb}, 3072 * mb},
		{spec.Limits{Memory: 2048 * mb, MemoryFrom: spec.MemoryHint, Reserved: 64 * mb}, 512 * mb},
		{spec.Limits{Memory: 3072 * mb, MemoryFrom: spec.MemoryHint}, 3072 * mb},
		{spec.Limits{Memory: 256 * mb, MemoryFrom: spec.MemoryLimit}, 256 * mb},
		{spec.Limits{Memory: 2048 * mb, MemoryFrom: spec.MemoryDefault}, 512 * mb},
	} {
		if got := (spec.Plan{Services: []spec.Service{{Limits: c.limits}}}).Memory(); got != c.want {
			t.Errorf("%+v: %d, want %d", c.limits, got, c.want)
		}
	}
}

func TestChangesOfTheNewFieldsAreSeen(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*spec.Plan)
		want   spec.What
	}{
		"secure":      {func(p *spec.Plan) { p.Web.Secure = true }, spec.PageChanged},
		"unforwarded": {func(p *spec.Plan) { p.Web.Unforwarded = true }, spec.PageChanged},
		"first":       {func(p *spec.Plan) { p.First = spec.FirstSignup }, spec.AdminChanged},
		"reserved":    {func(p *spec.Plan) { p.Services[0].Limits.Reserved = 1 }, spec.Behaviour},
		"takes":       {func(p *spec.Plan) { p.Takes = "data" }, spec.TakesChanged},
	} {
		now := demo()
		c.change(&now)
		got := spec.Diff(demo(), now)
		if len(got) != 1 || got[0].What != c.want || got[0].Weight != spec.Same {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAnEmptyValueIsAskedFor(t *testing.T) {
	t.Parallel()
	lines := []spec.Line{
		{Answer: spec.Asks, Code: spec.Placeholder, Detail: "KEY"},
		{Answer: spec.Asks, Code: spec.UnknownVariable, Detail: "HOST"},
		{Answer: spec.Said, Code: spec.SampleValue, Detail: "PASSWORD"},
	}
	if got := spec.Unanswered(lines); !slices.Equal(got, []string{"HOST", "KEY"}) {
		t.Error(got)
	}
}
