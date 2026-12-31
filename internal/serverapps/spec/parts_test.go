package spec_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func withParts() spec.Plan {
	service := func(name string, mounts ...spec.Mount) spec.Service {
		return spec.Service{
			Name: name, Image: spec.Image{Source: "docker.io/example/" + name, Digest: "sha256:" + strings.Repeat("0", 64)}, Mounts: mounts,
			Limits: spec.Limits{Memory: 2, MemoryAndSwap: 2, Processes: 1},
		}
	}
	return spec.Plan{
		App: "films", First: spec.FirstNone, Order: []string{"search", "series"},
		Services: []spec.Service{service("search"), service("series", spec.Mount{Kind: spec.FromShared, Name: "Media", Target: "/data"})},
		Folders:  []spec.Folder{{Kind: spec.Shared, Name: "Media"}},
		Secrets:  []spec.Secret{{Name: "series_key", Ref: "stash:films/series_key", Make: spec.MakeKey}},
		Web:      &spec.Web{Service: "search", Port: 80, Title: "Search"},
		Pages:    []spec.Page{{Service: "series", Port: 81, Title: "Series"}},
		Wanted:   []string{"Media/Series"},
		Parts: []spec.AppPart{
			{ID: "series", Name: "Series", Text: "Looks for episodes.", Use: true, Needs: []string{"torrents"}, Services: []string{"series"}},
			{ID: "torrents", Name: "Torrents", Text: "Downloads.", Services: []string{"torrents"}},
		},
		Settings: []spec.Setting{{
			Name: "folder", Says: "The folder Series", At: "series",
			Do:    []spec.Step{{Method: "POST", Path: "/folder", Body: "Series", Heads: map[string]string{"X-Key": "{series_key}"}, Status: 201}},
			Check: &spec.Step{Method: "GET", Path: "/folder", Status: 200},
		}},
	}
}

func TestAMachineHoldsThePartsToTheirRules(t *testing.T) {
	t.Parallel()
	if err := spec.Check(withParts()); err != nil {
		t.Fatal(err, withParts().SignInFaults())
	}
	for name, change := range map[string]func(p *spec.Plan){
		"a part that is on without its program": func(p *spec.Plan) { p.Parts[1].Use = true },
		"a program whose part is off":           func(p *spec.Plan) { p.Parts[0].Use = false },
		"a part twice":                          func(p *spec.Plan) { p.Parts[1].ID = "series" },
		"a part with another kind of name":      func(p *spec.Plan) { p.Parts[1].ID = "a/b" },
		"a need of nobody":                      func(p *spec.Plan) { p.Parts[0].Needs = []string{"usenet"} },
		"a need of itself":                      func(p *spec.Plan) { p.Parts[0].Needs = []string{"series"} },
		"the main page in a part":               func(p *spec.Plan) { p.Parts[0].Services = []string{"search", "series"} },
		"nothing that stays":                    func(p *spec.Plan) { p.Web = nil; p.Parts[0].Services = []string{"search", "series"} },
		"nine parts": func(p *spec.Plan) {
			for i := range 7 {
				p.Parts = append(p.Parts, spec.AppPart{ID: fmt.Sprint("p", i), Services: []string{fmt.Sprint("s", i)}})
			}
		},
		"pages with accounts":        func(p *spec.Plan) { p.First = "" },
		"a page of nobody":           func(p *spec.Plan) { p.Pages[0].Service = "torrents" },
		"the main page twice":        func(p *spec.Plan) { p.Pages[0].Service = "search" },
		"a page at no port":          func(p *spec.Plan) { p.Pages[0].Port = 0 },
		"no accounts and an admin":   func(p *spec.Plan) { p.Admin = &spec.Admin{Login: "a", Password: "b"} },
		"no accounts and a sign-in":  func(p *spec.Plan) { p.OneSignIn = ruled().OneSignIn },
		"no accounts and open":       func(p *spec.Plan) { p.Web.Open = []string{"/api"} },
		"no accounts and outside":    func(p *spec.Plan) { p.Web.Outside = true },
		"no accounts and their door": func(p *spec.Plan) { p.Web.SignIn = spec.SignInApp },
		"another owner":              func(p *spec.Plan) { p.First = "somebody" },
		"a folder elsewhere":         func(p *spec.Plan) { p.Wanted[0] = "Photos/Series" },
		"a folder that climbs":       func(p *spec.Plan) { p.Wanted[0] = "Media/../Series" },
		"a folder that is there":     func(p *spec.Plan) { p.Wanted[0] = "Media" },
		"a folder to read":           func(p *spec.Plan) { p.Services[1].Mounts[0].ReadOnly = true },
		"a setting at nobody's page": func(p *spec.Plan) { p.Settings[0].At = "torrents" },
		"a setting with a part off":  func(p *spec.Plan) { p.Settings[0].With = []string{"torrents"} },
		"a secret in a path":         func(p *spec.Plan) { p.Settings[0].Check.Path = "/{series_key}" },
	} {
		p := withParts()
		change(&p)
		if spec.Check(p) == nil {
			t.Error(name)
		}
	}
}

func TestAPartLacksWhatItNeedsAndStillHasAPlan(t *testing.T) {
	t.Parallel()
	p := withParts()
	if got := spec.PartsLacking(p); !slices.Equal(got, []string{"series"}) {
		t.Error(got)
	}
	p.Parts[1].Use = true
	if got := spec.PartsLacking(p); len(got) != 0 {
		t.Error(got)
	}
	p.Parts[1].Use, p.Parts[0].Use = false, false
	if got := spec.PartsLacking(p); len(got) != 0 {
		t.Error(got)
	}
}

func TestThePageKeyLeadsBack(t *testing.T) {
	t.Parallel()
	for _, x := range [][3]string{{"films", "", "films"}, {"films", "series", "films/series"}, {"films-and-more", "a-b", "films-and-more/a-b"}} {
		key := spec.PageKey(x[0], x[1])
		app, service, ok := spec.PageOf(key)
		if key != x[2] || !ok || app != x[0] || service != x[1] {
			t.Error(key, app, service, ok)
		}
	}
	for _, bad := range []string{"", "/", "films/", "/series", "films/a/b", "films/Series", "films/..", "Films", "films/a b", "docker/x"} {
		if app, service, ok := spec.PageOf(bad); ok || app != "" || service != "" {
			t.Errorf("%q: %q %q", bad, app, service)
		}
	}
}

func TestASecretOfTheFileStandsOnlyInWhatIsSent(t *testing.T) {
	t.Parallel()
	const word = "{series_key}"
	for name, x := range map[string]struct {
		change func(s *spec.Setting)
		code   spec.Code
	}{
		"a body":     {func(s *spec.Setting) { s.Do[0].Body = word }, ""},
		"a form":     {func(s *spec.Setting) { s.Do[0].Body, s.Do[0].Form = "", map[string]string{"key": word} }, ""},
		"a path":     {func(s *spec.Setting) { s.Do[0].Path = "/" + word }, spec.SecretHere},
		"an answer":  {func(s *spec.Setting) { s.Check.Has = []string{word} }, spec.SecretHere},
		"none of it": {func(s *spec.Setting) { s.Check.Lacks = []string{word} }, spec.SecretHere},
		"a source": {func(s *spec.Setting) {
			s.Do = append(s.Do, spec.Step{From: "series_key", Keep: map[string]string{"x": "(a)"}})
		}, spec.SecretHere},
		"kept":       {func(s *spec.Setting) { s.Do[0].Keep = map[string]string{"series_key": "(a)"} }, spec.BadName},
		"to Popcan":  {func(s *spec.Setting) { s.Do = append(s.Do, spec.Step{Popcan: word}) }, spec.BadValue},
		"for people": {func(s *spec.Setting) { s.Says = "The key " + word }, spec.BadValue},
	} {
		p := withParts()
		x.change(&p.Settings[0])
		var got []spec.Code
		for _, f := range p.SignInFaults() {
			got = append(got, f.Code)
		}
		if x.code == "" && len(got) > 0 || x.code != "" && !slices.Contains(got, x.code) {
			t.Errorf("%s: %v, want %q", name, got, x.code)
		}
	}
	if w := withParts().SecretWords(); !slices.Equal(w, []string{"series_key"}) {
		t.Error(w)
	}
	p := ruled()
	p.Secrets = []spec.Secret{{Name: "token", Ref: "stash:shelf/token"}}
	p.OneSignIn.Who.Heads = map[string]string{"X": "{token}"}
	if w := p.SecretWords(); len(w) != 0 || len(p.SignInFaults()) == 0 {
		t.Error("a round may keep a word that is a secret of the file", w, p.SignInFaults())
	}
	p = withParts()
	p.Secrets = append(p.Secrets, spec.Secret{Name: "password"})
	if f := p.SignInFaults(); len(f) != 1 || f[0] != (spec.SignInFault{Path: "secrets.password", Code: spec.NameTaken, Detail: "password"}) {
		t.Error(f)
	}
	p.Settings = nil
	if f := p.SignInFaults(); len(f) != 0 {
		t.Error("a file without steps has its own names", f)
	}
}

func TestWhatAStepMayLeaveOut(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		q      spec.Step
		method string
		status int
	}{
		"a look":        {spec.Step{Path: "/x"}, "GET", 200},
		"a body":        {spec.Step{Path: "/x", Body: "a"}, "POST", 200},
		"a form":        {spec.Step{Path: "/x", Form: map[string]string{}}, "POST", 200},
		"all said":      {spec.Step{Path: "/x", Body: "a", Method: "PUT", Status: 201}, "PUT", 201},
		"not to a page": {spec.Step{From: "a"}, "", 0},
	} {
		if q := x.q.WithDefaults(); q.Method != x.method || q.Status != x.status {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestASettingThatSendsAnotherSecretIsForTheOwner(t *testing.T) {
	t.Parallel()
	weight := func(change func(s *spec.Setting)) spec.Weight {
		now := withParts()
		change(&now.Settings[0])
		for _, c := range spec.Diff(withParts(), now) {
			if c.What == spec.SettingsChanged {
				return c.Weight
			}
		}
		return ""
	}
	if w := weight(func(s *spec.Setting) { s.Do[0].Path, s.Do[0].Body = "/notes", "{series_key}" }); w != spec.More {
		t.Error("an agent could have a key written where it can read it", w)
	}
	if w := weight(func(s *spec.Setting) { s.Do[0].Heads = nil }); w != spec.Same {
		t.Error(w)
	}
}

func TestWhatASwitchIsForTheOwner(t *testing.T) {
	t.Parallel()
	weights := func(old, now spec.Plan, what spec.What) (out []spec.Weight) {
		for _, c := range spec.Diff(old, now) {
			if c.What == what {
				out = append(out, c.Weight)
			}
		}
		return out
	}
	on := withParts()
	off := withParts()
	off.Parts[0].Use = false
	off.Services, off.Pages, off.Settings, off.Wanted, off.Secrets = off.Services[:1], nil, nil, nil, nil
	for what, want := range map[spec.What][]spec.Weight{
		spec.PartChanged: {spec.Same}, spec.PageChanged: {spec.Same}, spec.FolderWanted: {spec.Same}, spec.ServiceAdded: {spec.More},
	} {
		if got := weights(off, on, what); !slices.Equal(got, want) {
			t.Error(what, got)
		}
	}
	fixed := withParts()
	fixed.Parts = nil
	bare := off
	bare.Services = slices.Clone(off.Services)
	bare.Services[0].Image.Source = fixed.Services[1].Image.Source
	fixed.Services[0].Image.Source = bare.Services[0].Image.Source
	if got := weights(bare, fixed, spec.ServiceAdded); !slices.Equal(got, []spec.Weight{spec.More}) {
		t.Error("an update starts what the owner switched off", got)
	}
	bare.Parts = nil
	if got := weights(bare, fixed, spec.ServiceAdded); !slices.Equal(got, []spec.Weight{spec.Same}) {
		t.Error("the test shows nothing", got)
	}
}
