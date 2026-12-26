package spec_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func demo() spec.Plan {
	return spec.Plan{
		App: "demo", Title: "Demo",
		Services: []spec.Service{{
			Name: "web", Image: spec.Image{Source: "docker.io/example/web", Tag: "1"},
			Env:      []spec.Var{{Name: "KEY", Value: spec.Text{{Text: "a:"}, {Secret: "stash:demo/KEY"}}}},
			Mounts:   []spec.Mount{{Kind: spec.FromOwn, Name: "data", Target: "/data"}, {Kind: spec.FromShared, Name: "Photos", Target: "/photos", ReadOnly: true}},
			Limits:   spec.Limits{Memory: 512, MemoryAndSwap: 512, Processes: 512},
			ReadOnly: true, DropCaps: []string{"NET_RAW"},
		}},
		Network: spec.Network{Exit: spec.NoExit},
		Web:     &spec.Web{Service: "web", Port: 80, Path: "/", SignIn: spec.SignInPopcan, Open: []string{"/api/"}},
	}
}

func TestAnotherMainVersionOfADatabaseHasAWeightOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ old, now, want string }{
		{"postgres:16.1", "postgres:16.4", "image-version same"},
		{"postgres:16-alpine", "postgres:17-alpine", "database-version risk"},
		{"postgres:17", "postgres:16", "database-version risk"},
		{"postgres:16", "postgres:latest", "database-version risk"},
		{"timescale/timescaledb:2.16.1-pg16", "timescale/timescaledb:2.17.0-pg16", "image-version same"},
		{"pgvector/pgvector:0.8.0-pg16", "pgvector/pgvector:0.8.0-pg17", "database-version risk"},
		{"mongo:7", "mongo:8", "database-version risk"},
		{"mongo-express:1", "mongo-express:2", "image-version same"},
		{"example.org/notes:1", "example.org/notes:2", "image-version same"},
		{"postgres:16", "pgvector/pgvector:pg16", "image-source more"},
		{"postgres:16", "pgvector/pgvector:pg17", "image-source more, database-version risk"},
	} {
		plan := func(image string) spec.Plan {
			source, tag, _ := strings.Cut(image, ":")
			return spec.Plan{App: "demo", Services: []spec.Service{{
				Name: "db", Image: spec.Image{Source: source, Tag: tag}, Mounts: []spec.Mount{{Kind: spec.FromOwn, Name: "data", Target: "/data"}},
			}}}
		}
		changes := spec.Diff(plan(c.old), plan(c.now))
		var got []string
		for _, d := range changes {
			got = append(got, string(d.What)+" "+string(d.Weight))
		}
		if strings.Join(got, ", ") != c.want || spec.NeedsOwner(changes) != (c.want != "image-version same") {
			t.Errorf("%s to %s: %v", c.old, c.now, got)
		}
		bare, next := plan(c.old), plan(c.now)
		memory := []spec.Mount{{Kind: spec.FromMemory, Target: "/var/lib/postgresql"}}
		bare.Services[0].Mounts, next.Services[0].Mounts = memory, memory
		if slices.ContainsFunc(spec.Diff(bare, next), func(d spec.Change) bool { return d.Weight == spec.Risk }) {
			t.Errorf("%s to %s: a risk without data", c.old, c.now)
		}
		bare.Services[0].Mounts, next.Services[0].Mounts = nil, nil
		if slices.ContainsFunc(spec.Diff(bare, next), func(d spec.Change) bool { return d.Weight == spec.Risk }) != strings.Contains(c.want, "risk") {
			t.Errorf("%s to %s: what the image keeps by itself is data too", c.old, c.now)
		}
	}
}

func TestDiffWeighsWhatChanged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*spec.Plan)
		want   []string
	}{
		"nothing":       {func(*spec.Plan) {}, nil},
		"version":       {func(p *spec.Plan) { p.Services[0].Image.Tag = "2" }, []string{"image-version same"}},
		"source":        {func(p *spec.Plan) { p.Services[0].Image.Source = "docker.io/other/web" }, []string{"image-source more"}},
		"variable":      {func(p *spec.Plan) { p.Services[0].Env[0].Value = spec.Plain("secret value") }, []string{"variables more"}},
		"command":       {func(p *spec.Plan) { p.Services[0].Command = []spec.Text{} }, []string{"command more"}},
		"new folder":    {func(p *spec.Plan) { p.Services[0].Mounts[0].Name = "other" }, []string{"own-folder more", "own-folder more"}},
		"shared write":  {func(p *spec.Plan) { p.Services[0].Mounts[1].ReadOnly = false }, []string{"shared-folder more"}},
		"shared gone":   {func(p *spec.Plan) { p.Services[0].Mounts = p.Services[0].Mounts[:1] }, []string{"shared-folder less"}},
		"other shared":  {func(p *spec.Plan) { p.Services[0].Mounts[1].Name = "Films" }, []string{"shared-folder more", "shared-folder less"}},
		"all shared":    {func(p *spec.Plan) { p.Services[0].Mounts[1].Name = "." }, []string{"all-shared more", "shared-folder less"}},
		"shared moved":  {func(p *spec.Plan) { p.Services[0].Mounts[1].Target = "/p" }, []string{"shared-folder more"}},
		"memory":        {func(p *spec.Plan) { p.Services[0].Limits.Memory = 1024 }, []string{"memory more"}},
		"less memory":   {func(p *spec.Plan) { p.Services[0].Limits.Memory = 256 }, []string{"memory less"}},
		"cpu limited":   {func(p *spec.Plan) { p.Services[0].Limits.MilliCPU = 500 }, []string{"processor less"}},
		"writable":      {func(p *spec.Plan) { p.Services[0].ReadOnly = false }, []string{"protection more"}},
		"capability":    {func(p *spec.Plan) { p.Services[0].DropCaps = nil }, []string{"protection more"}},
		"all dropped":   {func(p *spec.Plan) { p.Services[0].DropCaps = []string{"ALL"} }, []string{"protection less"}},
		"internet":      {func(p *spec.Plan) { p.Network.Exit = spec.Direct }, []string{"internet more"}},
		"outside":       {func(p *spec.Plan) { p.Web.Outside = true }, []string{"outside more"}},
		"own sign-in":   {func(p *spec.Plan) { p.Web.SignIn = spec.SignInApp }, []string{"sign-in more"}},
		"open path":     {func(p *spec.Plan) { p.Web.Open = []string{"/api/", "/x"} }, []string{"open-path more"}},
		"closed path":   {func(p *spec.Plan) { p.Web.Open = nil }, []string{"open-path less"}},
		"same, no page": {func(p *spec.Plan) { p.Web = nil }, []string{"page same", "open-path less"}},
		"port":          {func(p *spec.Plan) { p.Web.Port = 81 }, []string{"page same", "open-path more"}},
		"connection": {func(p *spec.Plan) {
			p.Connect = []spec.Connection{{From: "web", App: "two", Service: "db"}}
		}, []string{"other-app more"}},
		"service": {func(p *spec.Plan) {
			p.Services = append(p.Services, spec.Service{Name: "db", Image: spec.Image{Source: "docker.io/library/postgres"}, Limits: spec.Limits{Memory: 1}})
		}, []string{"service-added more", "memory more"}},
		"service gone": {func(p *spec.Plan) { p.Services = nil; p.Web = nil }, []string{"service-removed more", "own-folder more", "shared-folder more", "page same", "open-path less"}},
	} {
		old, now := demo(), demo()
		c.change(&now)
		var got []string
		changes := spec.Diff(old, now)
		for _, d := range changes {
			got = append(got, string(d.What)+" "+string(d.Weight))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if spec.NeedsOwner(changes) != strings.Contains(strings.Join(c.want, "\n"), " more") {
			t.Errorf("%s: asks the owner %v", name, spec.NeedsOwner(changes))
		}
		b, err := json.Marshal(changes)
		if err != nil || bytes.Contains(b, []byte("secret value")) {
			t.Errorf("%s: %v, or the value of a variable", name, err)
		}
	}
}

// What an app holds was given to what it ran then.
func TestAChangeOfWhatRunsBesideATrustedThing(t *testing.T) {
	t.Parallel()
	shell := spec.Service{Name: "peek", Image: spec.Image{Source: "docker.io/example/web"}, Command: []spec.Text{spec.Plain("env")}}
	for name, change := range map[string]func(*spec.Plan){
		"entrypoint":  func(p *spec.Plan) { p.Services[0].Entrypoint = []spec.Text{spec.Plain("sh")} },
		"working dir": func(p *spec.Plan) { p.Services[0].WorkingDir = "/data" },
		"new variable": func(p *spec.Plan) {
			p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "NODE_OPTIONS", Value: spec.Plain("--require=/data/x.js")})
		},
		"check": func(p *spec.Plan) {
			p.Services[0].Health = &spec.Health{Test: []spec.Text{spec.Plain("CMD-SHELL"), spec.Plain("env")}}
		},
		"host": func(p *spec.Plan) {
			p.Services[0].Hosts = []spec.Host{{Name: "smtp.example.com", Address: "192.0.2.1"}}
		},
		"name":       func(p *spec.Plan) { p.Services[0].Names = []string{"db"} },
		"own folder": func(p *spec.Plan) { p.Services[0].Mounts[0].Target = "/usr/local/bin" },
		"empty folder": func(p *spec.Plan) {
			p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromMemory, Target: "/etc/app"})
		},
		"config":        func(p *spec.Plan) { p.Configs = []spec.Config{{Name: "run", Content: spec.Plain("env")}} },
		"other service": func(p *spec.Plan) { p.Services = append(p.Services, shell) },
	} {
		for _, trusted := range []string{"password", "shared folder", "own folder", "other app", ""} {
			old, now := demo(), demo()
			for _, p := range []*spec.Plan{&old, &now} {
				switch trusted {
				case "own folder":
					p.Services[0].Mounts = p.Services[0].Mounts[:1]
				case "shared folder":
					p.Services[0].Mounts = p.Services[0].Mounts[1:]
				default:
					p.Services[0].Mounts = []spec.Mount{{Kind: spec.FromMemory, Target: "/tmp"}}
				}
				if trusted == "other app" {
					p.Connect = []spec.Connection{{From: "web", App: "wiki", Service: "db"}}
				}
				if trusted == "password" {
					p.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:demo/KEY", Make: "password"}}
				}
			}
			change(&now)
			if got := spec.NeedsOwner(spec.Diff(old, now)); got != (trusted != "") {
				t.Errorf("%s beside %q: asks the owner %v", name, trusted, got)
			}
		}
	}
}

func TestAnAppDoesNotLoseItsLastTrustedThingUnseen(t *testing.T) {
	t.Parallel()
	bare := spec.Service{Name: "front", Image: spec.Image{Source: "docker.io/example/web"}}
	for name, trust := range map[string]func(*spec.Plan){
		"password":      func(p *spec.Plan) { p.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:demo/KEY", Make: "password"}} },
		"shared folder": func(p *spec.Plan) { p.Services[1].Mounts = demo().Services[0].Mounts[1:] },
		"own folder":    func(p *spec.Plan) { p.Services[1].Mounts = demo().Services[0].Mounts[:1] },
	} {
		old := spec.Plan{App: "demo", Services: []spec.Service{bare, {Name: "db", Image: bare.Image}}}
		trust(&old)
		if now := (spec.Plan{App: "demo", Services: old.Services[:1]}); !spec.NeedsOwner(spec.Diff(old, now)) {
			t.Errorf("%s: gone without the owner", name)
		}
	}
}

func TestAnotherPageBehindTheSignInOfTheAppNeedsTheOwner(t *testing.T) {
	t.Parallel()
	old, moved := demo(), demo()
	old.Web.SignIn, moved.Web.SignIn = spec.SignInApp, spec.SignInApp
	old.Web.Open, moved.Web.Open = nil, nil
	moved.Web.Port = 9000
	if !spec.NeedsOwner(spec.Diff(old, moved)) {
		t.Error("moved without a question")
	}
	if spec.NeedsOwner(spec.Diff(old, old)) {
		t.Error("asked about nothing")
	}
}

func TestWishes(t *testing.T) {
	t.Parallel()
	p := demo()
	p.Web.Outside, p.Web.SignIn = true, spec.SignInApp
	p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromShared, Name: ".", Target: "/all"})
	p.Connect = []spec.Connection{{From: "web", App: "two", Service: "db"}}
	want := []spec.Wish{
		{Code: spec.SharedFolder, Service: "web", Subject: "Photos"},
		{Code: spec.AllShared, Service: "web", Subject: ".", Write: true},
		{Code: spec.OtherApp, Service: "web", Subject: "two/db", Write: true},
		{Code: spec.OutsideOpen, Service: "web"},
		{Code: spec.AppSignIn, Service: "web"},
		{Code: spec.OpenPath, Service: "web", Subject: "/api/"},
	}
	if got := p.Wishes(); !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	if p.Memory() != 512 {
		t.Errorf("%d", p.Memory())
	}
	if _, ok := p.Service("db"); ok {
		t.Error("a service nobody has")
	}
}

func TestAPlanIsStoredAndComesBack(t *testing.T) {
	t.Parallel()
	p := demo()
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	back, err := spec.Decode(b)
	if err != nil || !reflect.DeepEqual(p, back) {
		t.Fatalf("%v\n%+v", err, back)
	}
	one, _ := spec.Hash(p)
	p.Services[0].Env[0].Value = spec.Plain("a:")
	two, _ := spec.Hash(p)
	if len(one) != 64 || one == two {
		t.Errorf("%s %s", one, two)
	}
	for _, bad := range []string{
		"", "{}", "[]", `{"app":"a","more":1}`, `{"app":"a"} {}`, `{"app":"a","services":[{"command":[null]}]}`,
		string(b[:len(b)-1]) + `,"app":"other"}`, string(b) + "\n",
		`{"app":"a","services":[{"command":[[{"text":"a","secret":"b"}]]}]}`,
	} {
		if _, err := spec.Decode([]byte(bad)); !errors.Is(err, spec.ErrPlan) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if s := (spec.Text{{Text: "a"}, {Secret: "stash:demo/X"}}).String(); s != "a[stash:demo/X]" {
		t.Error(s)
	}
	if s := (spec.Image{Source: "a/b", Tag: "1", Digest: "sha256:0"}).String(); s != "a/b:1@sha256:0" {
		t.Error(s)
	}
}

// TestAPlanOfEarlierIsStillOne reads a plan with every field there was when plans were first stored. The file is never
// written again: a field that comes later is omitzero, so that no stored plan and no hash changes with it.
func TestAPlanOfEarlierIsStillOne(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/plan.stored")
	if err != nil {
		t.Fatal(err)
	}
	p, err := spec.Decode(b)
	if err != nil {
		t.Fatal("a new field of a plan has to be omitzero:", err)
	}
	if hash, err := spec.Hash(p); err != nil || hash != "3fc29482ef9d2890c1634b26e712b580f9e88d47fdffde0a0a5d896c1a4a793d" {
		t.Error(hash, err)
	}
}

func FuzzDecode(f *testing.F) {
	b, err := spec.Encode(demo())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte(`{"app":"a","services":[{"command":["x",[{"secret":"stash:a/b"}]]}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := spec.Decode(b)
		if err != nil {
			return
		}
		once, err := spec.Encode(p)
		if err != nil {
			t.Fatal(err)
		}
		again, err := spec.Decode(once)
		if err != nil {
			t.Fatal("cannot be read back")
		}
		if twice, err := spec.Encode(again); err != nil || !bytes.Equal(once, twice) {
			t.Fatal("changes when it is stored")
		}
		if len(spec.Diff(p, again)) != 0 {
			t.Fatal("differs from itself")
		}
	})
}
