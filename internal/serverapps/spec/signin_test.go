package spec_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func signedIn() spec.Plan {
	return spec.Plan{
		App:      "shelf",
		Services: []spec.Service{{Name: "web", Env: []spec.Var{{Name: "TZ", Value: spec.Plain("UTC")}}}, {Name: "db"}},
		OneSignIn: &spec.OneSignIn{
			Way: spec.WayOIDC, Back: []string{"/back"}, Set: map[string][]spec.Var{"web": {{Name: "ISSUER", Value: spec.Plain("popcan")}}},
			Round: []spec.Step{{Method: "GET", Path: "/in", Status: 302, Leads: "to"}, {Popcan: "{to}"}, {From: "to", Keep: map[string]string{"token": "t=(.+)"}}},
		},
		Settings: []spec.Setting{{Name: "books", Says: "A library", Do: []spec.Step{{Method: "POST", Path: "/x", Status: 200}}, Check: &spec.Step{Method: "GET", Path: "/x", Status: 200, Lacks: []string{"none"}}}},
	}
}

func TestTheSignInIsOnlyInTheContainersOfNow(t *testing.T) {
	p := signedIn()
	before, err := spec.Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	on := p.WithSignIn(true)
	if env := on.Services[0].Env; !on.OneSignIn.Use || len(env) != 2 || env[1].Name != "ISSUER" || len(on.Services[1].Env) != 0 {
		t.Errorf("%+v", on)
	}
	if off := p.WithSignIn(false); off.OneSignIn.Use || len(off.Services[0].Env) != 1 {
		t.Errorf("%+v", off)
	}
	if after, err := spec.Hash(p); err != nil || after != before || p.OneSignIn.Use || len(p.Services[0].Env) != 1 {
		t.Errorf("the kept plan changed: %+v %v", p, err)
	}
	for name, x := range map[string]spec.Plan{"with it": on, "twice": on.WithSignIn(true), "without it again": on.WithSignIn(false)} {
		if hash, err := spec.Hash(x); err != nil || hash != before {
			t.Errorf("%s it is another plan: %v", name, err)
		}
	}
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := spec.Decode(b); err != nil || again.OneSignIn.Round[2].From != "to" || again.Settings[0].Check.Lacks[0] != "none" {
		t.Errorf("%+v %v", again, err)
	}
}

func TestAVariableOfTheOwnerStays(t *testing.T) {
	p := signedIn()
	if p.SignInTaken() {
		t.Error("nobody set it")
	}
	p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "ISSUER", Value: spec.Plain("mine")})
	if env := p.WithSignIn(true).Services[0].Env; !p.SignInTaken() || len(env) != 2 || env[1].Value.String() != "mine" {
		t.Errorf("%+v", env)
	}
}

func TestWhatFollowsTheAddress(t *testing.T) {
	p := signedIn()
	if p.HoldsAddress() || !p.FollowsAddress() {
		t.Error("its settings follow, its containers do not")
	}
	p.OneSignIn.Way = spec.WayAccounts
	if p.FollowsAddress() {
		t.Error("accounts know no address")
	}
	p.OneSignIn = nil
	if p.FollowsAddress() || p.SignInTaken() || p.WithSignIn(true).OneSignIn != nil {
		t.Error("it has no sign-in")
	}
}

func TestAStepMayLeaveOutWhatIsUsual(t *testing.T) {
	shared := spec.Run{Service: "web", Args: []string{"occ"}}
	q := spec.Step{Run: &shared}.WithDefaults()
	if !slices.Equal(q.Run.Exit, []int{0}) || q.Method != "" || q.Status != 0 || shared.Exit != nil {
		t.Errorf("a program: %+v %+v", q, shared)
	}
	if q := (spec.Step{Run: &spec.Run{Exit: []int{0, 1}}}).WithDefaults(); !slices.Equal(q.Run.Exit, []int{0, 1}) {
		t.Errorf("a program with codes: %+v", q.Run)
	}
	if q := (spec.Step{Merge: &spec.Merge{Path: "/config", With: "{}"}}).WithDefaults(); q.Method != http.MethodPut || q.Status != 200 {
		t.Errorf("a document: %+v", q)
	}
	if q := (spec.Step{Method: http.MethodPatch, Merge: &spec.Merge{Path: "/config", With: "{}"}}).WithDefaults(); q.Method != http.MethodPatch {
		t.Errorf("a document sent in another way: %+v", q)
	}
}
