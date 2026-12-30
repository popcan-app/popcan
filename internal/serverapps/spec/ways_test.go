package spec_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func stored(use bool) spec.Plan {
	p := demo()
	p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "S3_KEY", Value: spec.Text{{Given: "PopcanS3Key"}}})
	p.Storage = []spec.Storage{{Name: "files", Ask: "Pictures", Use: use, Set: map[string][]spec.Var{"web": {{Name: "S3", Value: spec.Plain("yes")}}}}}
	return p
}

func TestOnlyAnAppThatUsesAWayHasOne(t *testing.T) {
	t.Parallel()
	if got := stored(false).Ways(); len(got) != 0 {
		t.Error(got)
	}
	if got := stored(true).Ways(); !slices.Equal(got, []spec.Way{{Name: spec.WayStorage, Port: 9000}}) {
		t.Error(got)
	}
	names, ports := map[string]bool{}, map[int]bool{}
	for _, w := range spec.AllWays() {
		if names[w.Name] || ports[w.Port] {
			t.Errorf("twice: %+v", w)
		}
		names[w.Name], ports[w.Port] = true, true
	}
}

func TestAValuePopcanGivesIsStoredByItsNameAlone(t *testing.T) {
	t.Parallel()
	b, err := spec.Encode(stored(true))
	if err != nil {
		t.Fatal(err)
	}
	p, err := spec.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Given(); !slices.Equal(got, []string{"PopcanS3Key"}) {
		t.Error(got)
	}
	v := p.Services[0].Env[1].Value
	if _, plain := v.Plain(); plain || v.String() != "[given:PopcanS3Key]" {
		t.Error(v)
	}
	for _, bad := range []string{`{"given":"Key"}`, `{"given":"Popcan"}`, `{"given":"PopcanS3Key","text":"a"}`} {
		if _, err := spec.Decode([]byte(`{"app":"a","services":[{"command":[[` + bad + `]]}]}`)); !errors.Is(err, spec.ErrPlan) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestStorageAndSoftLimitOfAPlanAMachineMayRun(t *testing.T) {
	t.Parallel()
	good := func() spec.Plan {
		return spec.Plan{
			App: "demo", Order: []string{"web"}, Services: []spec.Service{{
				Name: "web", Image: spec.Image{Source: "docker.io/example/web", Digest: "sha256:" + strings.Repeat("0", 64)},
				Limits: spec.Limits{Memory: 2, MemoryAndSwap: 2, Processes: 1, Soft: 1},
			}},
			Storage: []spec.Storage{{Name: "files", Set: map[string][]spec.Var{"web": nil}}},
		}
	}
	if err := spec.Check(good()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(p *spec.Plan){
		"a soft limit above the hard one": func(p *spec.Plan) { p.Services[0].Limits.Soft = 3 },
		"a name twice":                    func(p *spec.Plan) { p.Storage = append(p.Storage, p.Storage[0]) },
		"another service":                 func(p *spec.Plan) { p.Storage[0].Set = map[string][]spec.Var{"db": nil} },
		"no name":                         func(p *spec.Plan) { p.Storage[0].Name = "Files" },
		"too many": func(p *spec.Plan) {
			p.Storage = []spec.Storage{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "e"}}
		},
	} {
		p := good()
		change(&p)
		if err := spec.Check(p); err == nil {
			t.Error(name)
		}
	}
}

func TestTheNamesOfPopcansOwnApps(t *testing.T) {
	t.Parallel()
	name := spec.HiddenApp("storage", "abc")
	if !spec.PopcansOwn(name) || !spec.ValidApp(name) || !spec.PopcansOwn("popcan") || spec.PopcansOwn("popcanny") {
		t.Error(name)
	}
}
