package spec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func ruled() spec.Plan {
	p := signedIn()
	p.Order = []string{"web", "db"}
	for i := range p.Services {
		p.Services[i].Image = spec.Image{Source: "docker.io/example/web", Digest: "sha256:" + strings.Repeat("0", 64)}
		p.Services[i].Limits = spec.Limits{Memory: 2, MemoryAndSwap: 2, Processes: 1}
	}
	p.Web = &spec.Web{Service: "web", Port: 80}
	p.OneSignIn.Form = "/login"
	p.OneSignIn.Who = &spec.Step{Method: "GET", Path: "/me", Status: 200, Keep: map[string]string{"who": "id=(.+)"}}
	p.Settings[0].Do[0].Method = "PUT"
	return p
}

func TestAMachineRunsNoPlanWhoseSignInBreaksARule(t *testing.T) {
	t.Parallel()
	if err := spec.Check(ruled()); err != nil {
		t.Fatal(err, ruled().SignInFaults())
	}
	if err := spec.Check(ruled().WithSignIn(true)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(p *spec.Plan){
		"another way":          func(p *spec.Plan) { p.OneSignIn.Way = "saml" },
		"another service":      func(p *spec.Plan) { p.OneSignIn.Set["cache"] = nil },
		"a path to a stranger": func(p *spec.Plan) { p.OneSignIn.Round[0].Path = "http://other.example/" },
		"no check":             func(p *spec.Plan) { p.Settings[0].Check = nil },
	} {
		p := ruled()
		change(&p)
		if spec.Check(p) == nil {
			t.Error(name)
		}
	}
}

func TestHowAFamilyGetsInNeverChangesAtNight(t *testing.T) {
	t.Parallel()
	with, without := ruled(), ruled()
	without.OneSignIn, without.Settings = nil, nil
	weight := func(old, new spec.Plan, what spec.What) (out []spec.Weight) {
		for _, c := range spec.Diff(old, new) {
			if c.What == what {
				out = append(out, c.Weight)
			}
		}
		return out
	}
	if got := weight(without, with, spec.OneSignInChanged); !slices.Equal(got, []spec.Weight{spec.More}) || !spec.NeedsOwner(spec.Diff(without, with)) {
		t.Error("the first sign-in", got)
	}
	if got := weight(without, with, spec.SettingsChanged); !slices.Equal(got, []spec.Weight{spec.Same}) {
		t.Error("the first settings", got)
	}
	settings := ruled()
	settings.OneSignIn = nil
	if spec.NeedsOwner(spec.Diff(without, settings)) {
		t.Error("settings alone need nobody", spec.Diff(without, settings))
	}
	text := ruled()
	text.OneSignIn.Round = slices.Clone(text.OneSignIn.Round)
	text.OneSignIn.Round[0].Path = "/other"
	if got := weight(with, text, spec.OneSignInChanged); !slices.Equal(got, []spec.Weight{spec.Same}) || spec.NeedsOwner(spec.Diff(with, text)) {
		t.Error("another request", got)
	}
	set := ruled()
	set.OneSignIn.Set = map[string][]spec.Var{"web": {{Name: "ISSUER", Value: spec.Plain("other")}}}
	if got := weight(with, set, spec.Variables); !slices.Equal(got, []spec.Weight{spec.More}) {
		t.Error("a variable of an app that signs people in", got)
	}
	command := ruled()
	command.Services[0].Command = []spec.Text{spec.Plain("other")}
	if got := weight(with, command, spec.RunsOther); !slices.Equal(got, []spec.Weight{spec.More}) {
		t.Error("another command", got)
	}
	if got := spec.Diff(with, with.WithSignIn(false)); len(got) != 0 {
		t.Error(got)
	}
}
