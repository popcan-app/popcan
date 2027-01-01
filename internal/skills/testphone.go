package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	screenFile = "fixtures/ui.json"
	appsFile   = "fixtures/apps.json"
)

// testApps are the apps a skill says it drives, its own first, also while something else about it is wrong.
func (s *Service) testApps(ctx context.Context, files scripthost.Files) []string {
	if _, ok := files["index.ts"]; !ok {
		return nil
	}
	d, err := s.host.Describe(ctx, files, "index.ts", scripthost.Env{Modules: s.stubModules(), Limits: scripthost.Limits{Timeout: 10 * time.Second}})
	if err != nil {
		return nil
	}
	var meta struct {
		App  string   `json:"app"`
		Apps []string `json:"apps"`
	}
	_ = json.Unmarshal(d.Meta, &meta)
	apps := append([]string{meta.App}, meta.Apps...)
	for _, f := range d.Functions {
		for _, n := range f.Needs {
			if pkg, ok := strings.CutPrefix(n, "apps:"); ok && pkg != "*" {
				apps = append(apps, pkg)
			}
		}
	}
	return apps
}

// testDevices is the phone of a test: the apps of the skill and of its fixtures, with the recorded screen as that of the app it shows.
func testDevices(files scripthost.Files, apps []string) *fake.Devices {
	devs := fake.New()
	var tree *agenttools.UINode
	unseen := screenFile + " is not there; save in it what devices.tree() answers on the phone"
	if raw, ok := files[screenFile]; ok {
		if json.Unmarshal([]byte(raw), &tree) != nil || tree == nil || reflect.DeepEqual(*tree, agenttools.UINode{}) {
			tree, unseen = nil, screenFile+" is not one node { text, resource, bounds, children } as devices.tree() answers it"
		}
	}
	owner := ""
	all := []agenttools.App{}
	add := func(a agenttools.App) {
		if agenttools.ValidPackage(a.Package) && !slices.ContainsFunc(all, func(x agenttools.App) bool { return x.Package == a.Package }) {
			all = append(all, a)
		}
	}
	for _, pkg := range apps {
		add(agenttools.App{Package: pkg})
	}
	if tree != nil {
		owner = screenOwner(*tree)
		add(agenttools.App{Package: owner})
	}
	for _, a := range fixtureApps(files) {
		add(a)
	}
	if len(all) > 0 {
		devs.SetApps(all)
	}
	switch {
	case tree == nil && len(all) > 0:
		devs.RecordNothing(all[0].Package, unseen)
	case tree == nil:
	case owner == "" && len(all) == 0:
		devs.SetTree(*tree)
	case owner == "":
		devs.Record(all[0].Package, *tree)
	default:
		devs.Record(owner, *tree)
	}
	return devs
}

func screenOwner(root agenttools.UINode) string {
	if pkg := topPackage(root); pkg != "" {
		return pkg
	}
	owner := ""
	walkTree(root, func(n agenttools.UINode) bool {
		if pkg, _, ok := strings.Cut(n.Resource, ":id/"); ok && pkg != "android" && agenttools.ValidPackage(pkg) {
			owner = pkg
		}
		return owner == ""
	})
	return owner
}

// fixtureApps are the apps the fixtures name: fixtures/apps.json is a list of packages or of { package, label }.
func fixtureApps(files scripthost.Files) []agenttools.App {
	var out []agenttools.App
	var listed []json.RawMessage
	_ = json.Unmarshal([]byte(files[appsFile]), &listed)
	for _, raw := range listed {
		var a agenttools.App
		if json.Unmarshal(raw, &a.Package) == nil || json.Unmarshal(raw, &a) == nil {
			out = append(out, a)
		}
	}
	var flows []struct {
		Package string `json:"package"`
	}
	_ = json.Unmarshal([]byte(files[trafficFile]), &flows)
	for _, f := range flows {
		out = append(out, agenttools.App{Package: f.Package})
	}
	var phone struct {
		Apps []string `json:"apps"`
	}
	_ = json.Unmarshal([]byte(files["fixtures/files.json"]), &phone)
	for _, pkg := range phone.Apps {
		out = append(out, agenttools.App{Package: pkg})
	}
	return out
}

func testRun(files scripthost.Files, devs *fake.Devices, app string) *scripthost.Run {
	ring, has := testTraffic(files, app)
	st := &runState{check: checker{
		devices: devs, web: fake.WebContent{}, appdata: agenttools.AppDataOr(nil), codes: testCodes(files), granted: []string{"*"},
		slug: "test", tick: 10 * time.Millisecond, still: true,
		flows: trafficSource{ring: ring, work: testWork, mark: func() uint64 { return 0 }, fixtures: has},
	}}
	return &scripthost.Run{Checkpoint: func(ctx context.Context, cp scripthost.Checkpoint) (json.RawMessage, error) {
		v, err := st.checkpoint(ctx, cp)
		return v, checkWords(devs, cp, err, has)
	}}
}

// checkWords says in a test what a checkpoint expected and what the fixtures have instead.
func checkWords(devs *fake.Devices, cp scripthost.Checkpoint, err error, flows string) error {
	if err == nil {
		return nil
	}
	ce, ok := err.(*scripthost.CheckpointError) //nolint:errorlint // evaluate answers it as it is
	if !ok {
		return nameCheck(cp, err)
	}
	text := fmt.Sprintf("checkpoint %q failed: %s", ce.Name, ce.Kind)
	if len(ce.Expected) > 0 {
		text += "; expected " + string(ce.Expected)
	}
	switch {
	case ce.Kind == scripthost.FailFlow:
		text += "; " + flows
	case ce.Kind == scripthost.FailUI, ce.Kind == scripthost.FailApp:
		text += "; the " + devs.Shown()
	case len(ce.Observed) > 0:
		text += ", found " + string(ce.Observed)
	}
	return &callError{text: text, err: err}
}
