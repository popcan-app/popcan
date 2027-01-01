package shelf

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheSignInKeepsWhatTheStepsAskWith(t *testing.T) {
	t.Parallel()
	with := map[string]string{"Authorization": "Bearer {token}"}
	signIn := []Request{{Method: "POST", Path: "/login", Body: `{"n":"{login}","p":"{password}"}`, Status: 200, Keep: map[string]string{"token": "t=(.+)"}}}
	plan := func(change func(*spec.Plan)) spec.Plan {
		p := spec.Plan{
			OneSignIn: &spec.OneSignIn{
				Way:    spec.WayOIDC,
				Enable: []spec.Step{{Method: "PATCH", Path: "/set", Heads: with, Body: `{"at":"{address}/.popcan/signin","of":"{issuer}","as":"{client}","by":"{secret}"}`, Status: 200}},
				Round:  []spec.Step{{Method: "GET", Path: "/in", Status: 302, Leads: "to"}, {Popcan: "{to}"}, {Method: "GET", Path: "{backpath}", Status: 200, Keep: map[string]string{"token": "t=(.+)"}}},
				Who:    &spec.Step{Method: "GET", Path: "/me", Heads: with, Status: 200, Keep: map[string]string{"who": "id=(.+)"}},
			},
			Settings: []spec.Setting{{
				Name: "books", Do: []spec.Step{{Method: "POST", Path: "/list", Heads: with, Status: 200, Keep: map[string]string{"list": "id=(.+)"}}, {Method: "POST", Path: "/list/{list}/scan", Heads: with, Status: 200}},
				Check: &spec.Step{Method: "GET", Path: "/list/{list}", Heads: with, Status: 200},
			}},
		}
		if change != nil {
			change(&p)
		}
		return p
	}
	for name, x := range map[string]struct {
		plan spec.Plan
		test Test
		says string
	}{
		"as it is":               {plan: plan(nil), test: Test{SignIn: signIn, Enter: &Enter{}}},
		"nothing to do":          {test: Test{SignIn: signIn}},
		"nobody signs in":        {plan: plan(nil), test: Test{SignIn: signIn}, says: "no enter"},
		"other steps of enter":   {plan: plan(nil), test: Test{SignIn: signIn, Enter: &Enter{Steps: []Request{{Method: "GET", Path: "/", Status: 200}}}}, says: "{token}"},
		"a word of the round":    {plan: plan(func(p *spec.Plan) { p.OneSignIn.Enable[0].Path = "/{to}" }), test: Test{SignIn: signIn, Enter: &Enter{}}, says: "{to}"},
		"a word before its step": {plan: plan(func(p *spec.Plan) { p.Settings[0].There = &spec.Step{Path: "/{list}"} }), test: Test{SignIn: signIn, Enter: &Enter{}}, says: "{list}"},
		"a part of a lost answer": {plan: plan(func(p *spec.Plan) {
			p.OneSignIn.After = []spec.Step{{From: "page", Keep: map[string]string{"x": "(.)"}}}
		}), test: Test{SignIn: signIn, Enter: &Enter{}}, says: "{page}"},
		"a word of a link": {plan: plan(func(p *spec.Plan) {
			p.OneSignIn.Link = []spec.Step{{Method: "POST", Path: "/{tokn}"}}
		}), test: Test{SignIn: signIn, Enter: &Enter{}}, says: "{tokn}"},
		"a word of a document": {plan: plan(func(p *spec.Plan) {
			p.Settings[0].Do = []spec.Step{{Merge: &spec.Merge{Path: "/x", With: `{"a":"{tokn}"}`}}}
		}), test: Test{SignIn: signIn, Enter: &Enter{}}, says: "{tokn}"},
		"what a program reads": {plan: plan(func(p *spec.Plan) {
			p.OneSignIn = &spec.OneSignIn{Way: spec.WayAccounts, Person: []spec.Step{{Run: &spec.Run{Service: "web", Args: []string{"add"}, Input: "{name} {ownerpassword} {tokn}"}}}}
		}), test: Test{SignIn: signIn, Enter: &Enter{}}, says: "{tokn}"},
		"only settings": {plan: plan(func(p *spec.Plan) { p.OneSignIn = nil }), test: Test{SignIn: signIn, Enter: &Enter{}}},
	} {
		err := x.test.serves(x.plan)
		if x.says == "" && err != nil || x.says != "" && (!errors.Is(err, ErrShelf) || !strings.Contains(err.Error(), x.says)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
