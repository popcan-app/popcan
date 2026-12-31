package spec_test

import (
	"reflect"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestWhatGoingBackSwitches(t *testing.T) {
	t.Parallel()
	plan := func(services []string, parts ...spec.AppPart) spec.Plan {
		p := spec.Plan{Parts: parts}
		for _, s := range services {
			p.Services = append(p.Services, spec.Service{Name: s})
		}
		return p
	}
	part := func(id string, use bool) spec.AppPart { return spec.AppPart{ID: id, Use: use, Services: []string{id}} }
	for name, x := range map[string]struct {
		now, then spec.Plan
		want      []spec.AppPart
	}{
		"nothing":                   {plan([]string{"a"}, part("a", true)), plan([]string{"a"}, part("a", true)), []spec.AppPart{}},
		"on then":                   {plan(nil, part("a", false)), plan([]string{"a"}, part("a", true)), []spec.AppPart{part("a", true)}},
		"it was fixed then":         {plan([]string{"a"}, part("a", true)), plan([]string{"a"}), []spec.AppPart{}},
		"it was not there then":     {plan([]string{"a"}, part("a", true)), plan(nil), []spec.AppPart{part("a", false)}},
		"off now and not there":     {plan(nil, part("a", false)), plan(nil), []spec.AppPart{}},
		"a part that is fixed now":  {plan([]string{"a"}), plan(nil, part("a", false)), []spec.AppPart{part("a", false)}},
		"a part that is gone since": {plan(nil), plan([]string{"a"}, part("a", true)), []spec.AppPart{part("a", true)}},
	} {
		if got := spec.Switched(x.now, x.then); !reflect.DeepEqual(got, x.want) {
			t.Errorf("%s: %+v, want %+v", name, got, x.want)
		}
	}
}

func TestAPartHasDataOfItsOwn(t *testing.T) {
	t.Parallel()
	mount := func(kind spec.MountKind, name string) spec.Mount {
		return spec.Mount{Kind: kind, Name: name, Target: "/x"}
	}
	p := spec.Plan{Services: []spec.Service{
		{Name: "a", Mounts: []spec.Mount{mount(spec.FromOwn, "a"), mount(spec.FromOwn, "both")}},
		{Name: "b", Mounts: []spec.Mount{mount(spec.FromOwn, "both"), mount(spec.FromShared, "Media"), mount(spec.FromMemory, "")}},
		{Name: "c", Mounts: []spec.Mount{mount(spec.FromOwn, "both"), mount(spec.FromOwn, "c")}},
	}}
	for service, want := range map[string]bool{"a": true, "b": false, "c": true} {
		if p.OwnData([]string{service}) != want {
			t.Errorf("%s: want %v", service, want)
		}
	}
}
