package spec

import (
	"errors"
	"strings"
	"testing"
)

func TestAPlanAMachineMayRun(t *testing.T) {
	t.Parallel()
	good := func() Plan {
		s := Service{
			Name: "web", Image: Image{Source: "docker.io/example/web", Digest: "sha256:" + strings.Repeat("0", 64)},
			Mounts: []Mount{{Kind: FromOwn, Name: "data", Target: "/data"}, {Kind: FromConfig, Name: "c", Target: "/etc/c"}, {Kind: FromMemory, Target: "/dev/shm"}},
			Limits: Limits{Memory: 1, MemoryAndSwap: 1, Processes: 1}, Needs: []Need{{Service: "db"}},
		}
		db := s
		db.Name, db.Needs, db.Mounts = "db", nil, nil
		return Plan{
			App: "demo", Services: []Service{s, db}, Order: []string{"db", "web"}, Folders: []Folder{{Kind: Own, Name: "data", From: "web"}},
			Configs: []Config{{Name: "c"}}, Web: &Web{Service: "web", Port: 80},
		}
	}
	if err := Check(good()); err != nil {
		t.Fatal(err)
	}
	to := func(from, app, service string) func(*Plan) {
		return func(p *Plan) { p.Connect = append(p.Connect, Connection{From: from, App: app, Service: service}) }
	}
	connected := good()
	to("web", "other", "db")(&connected)
	if err := Check(connected); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Plan){
		"a name that climbs":     func(p *Plan) { p.App = "../demo" },
		"a tag alone":            func(p *Plan) { p.Services[0].Image.Digest = "" },
		"half a digest":          func(p *Plan) { p.Services[0].Image.Digest = "sha256:00" },
		"no limit":               func(p *Plan) { p.Services[0].Limits.Memory = 0 },
		"hidden swap":            func(p *Plan) { p.Services[0].Limits.MemoryAndSwap = 2 },
		"endless processes":      func(p *Plan) { p.Services[0].Limits.Processes = 0 },
		"a folder that climbs":   func(p *Plan) { p.Folders[0].Name, p.Services[0].Mounts[0].Name = "../two", "../two" },
		"a folder of the host":   func(p *Plan) { p.Folders[0].Name, p.Services[0].Mounts[0].Name = "/etc", "/etc" },
		"a folder nobody named":  func(p *Plan) { p.Services[0].Mounts[0].Name = "other" },
		"another kind":           func(p *Plan) { p.Services[0].Mounts[0].Kind = "bind" },
		"an end without an end":  func(p *Plan) { p.Services[0].Stop.Grace = MaxGrace + 1 },
		"over the kernel":        func(p *Plan) { p.Services[0].Mounts[0].Target = "/proc/sys" },
		"over a device":          func(p *Plan) { p.Services[0].Mounts[0].Target = "/dev/null" },
		"over everything":        func(p *Plan) { p.Services[0].Mounts[0].Target = "/" },
		"one target twice":       func(p *Plan) { p.Services[0].Mounts[1].Target = "/data" },
		"a wrong order":          func(p *Plan) { p.Order = []string{"web", "db"} },
		"a service twice":        func(p *Plan) { p.Order = []string{"db", "db"} },
		"a service left out":     func(p *Plan) { p.Order = []string{"db"} },
		"a page of nobody":       func(p *Plan) { p.Web.Service = "other" },
		"a page without a port":  func(p *Plan) { p.Web.Port = 0 },
		"a need of nobody":       func(p *Plan) { p.Services[0].Needs[0].Service = "other" },
		"a config nobody wrote":  func(p *Plan) { p.Configs = nil },
		"a connection of nobody": to("other", "two", "web"),
		"a connection to itself": to("web", "demo", "db"),
		"a connection upwards":   to("web", "../two", "web"),
		"a connection to a flag": to("web", "two", "--db"),
		"a connection twice":     func(p *Plan) { to("web", "two", "db")(p); to("web", "two", "db")(p) },
		"too many connections": func(p *Plan) {
			for i := range MaxConnections + 1 {
				to("web", "two", "db"+strings.Repeat("x", i))(p)
			}
		},
		"an image like an option": func(p *Plan) { p.Services[0].Image.Source = "--privileged" },
	} {
		p := good()
		change(&p)
		if err := Check(p); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNamesThatFoldersOfTheEngineHave(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"containers", "docker"} {
		if ValidApp(name) {
			t.Error(name)
		}
	}
	if !ValidApp("containers2") {
		t.Error("a name like them is refused")
	}
}
