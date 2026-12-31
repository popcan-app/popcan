package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const signing = `name: books
services:
  web:
    image: docker.io/example/books:1
    environment:
      TZ: $TZ
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets:
    KEY: {make: password}
x-popcan-pack:
 title: Books and more
 setup:
  signin:
    way: oidc
    back: [/auth/callback, /sub/auth/callback]
    form: /login?auto=0
    set:
      web:
        ISSUER: $PopcanSignInIssuer/token
        PAIR: $PopcanSignInClient:$PopcanSignInSecret:$KEY
    own: {method: GET, path: /api/settings, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['"openid"'], lacks: ['"issuer":"{issuer}"']}
    filled: {method: GET, path: /api/settings, heads: {Authorization: "Bearer {token}"}, status: 200, has: ['"issuer":"'], lacks: ['"issuer":"{issuer}"']}
    enable:
      - method: PATCH
        path: /api/settings
        heads: {Authorization: "Bearer {token}"}
        body: >-
          {"issuer":"{issuer}",
           "ask":"{address}/.popcan/signin",
           "client":"{client}","secret":"{secret}"}
        status: 200
    still: {method: GET, path: /api/settings, status: 200, has: ['"issuer":"{issuer}"']}
    renew:
      - {method: PATCH, path: /api/settings, body: '{"ask":"{address}/.popcan/signin"}', status: 200}
    round:
      - {method: GET, path: "/auth/openid?callback=/login", status: 302, leads: to}
      - {popcan: "{to}"}
      - {method: GET, path: "{backpath}", status: 302, leads: page}
      - {keep: {token: "accessToken=([^&]+)"}, from: page}
    who: {method: GET, path: /api/me, heads: {Authorization: "Bearer {token}"}, status: 200, keep: {who: '"id":"([^"]+)"'}}
    after:
      - {method: PATCH, path: /api/settings, body: '{"register":true}', status: 200}
    store: {session: "{token}"}
  settings:
    - name: shelf
      says: A library for the folder Books
      there: {method: GET, path: /api/libraries, status: 200, has: ['"kind"']}
      do:
        - {method: POST, path: /api/libraries, body: '{"name":"Books"}', status: 200, keep: {library: '"id":"([^"]+)"'}}
        - {method: POST, path: "/api/libraries/{library}/scan", status: 200}
      check: {method: GET, path: /api/libraries, status: 200, has: ['"name":"Books"']}
`

func TestASignInWithPopcanIsRead(t *testing.T) {
	t.Parallel()
	p, lines := Read(Files{Compose: []byte(signing)}, berlin)
	if spec.Blocked(lines) || p.OneSignIn == nil || len(p.Settings) != 1 {
		t.Fatalf("%+v", lines)
	}
	s := p.OneSignIn
	if s.Way != spec.WayOIDC || len(s.Back) != 2 || len(s.Round) != 4 || s.Round[0].Leads != "to" || s.Round[1].Popcan != "{to}" || s.Round[3].From != "page" ||
		s.Own.Lacks[0] != `"issuer":"{issuer}"` || s.Filled == nil || s.Filled.Has[0] != `"issuer":"` || !strings.HasPrefix(s.Enable[0].Body, `{"issuer":"{issuer}",`) || s.Who.Keep["who"] == "" || s.Use {
		t.Errorf("%+v", s)
	}
	if got := env(t, p, "web"); got != "TZ=Europe/Berlin" {
		t.Error(got)
	}
	if p.HoldsAddress() || !p.FollowsAddress() || len(p.Ways()) != 0 || len(p.Given()) != 0 {
		t.Error("the containers of a plan nobody uses know the sign-in", p.Ways(), p.Given())
	}
	on := p.WithSignIn(true)
	if got := env(t, on, "web"); got != "TZ=Europe/Berlin ISSUER=[given:PopcanSignInIssuer]/token PAIR=[given:PopcanSignInClient]:[given:PopcanSignInSecret]:[stash:books/KEY]" {
		t.Error(got)
	}
	if w := on.Ways(); len(w) != 1 || w[0] != (spec.Way{Name: spec.WaySignIn, Port: 9001}) {
		t.Error(w)
	}
	if w := p.RecipeWords(); !slices.Equal(w, []string{"token"}) {
		t.Error("what the pack has to keep", w)
	}
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Decode(b); err != nil {
		t.Error("the plan does not come back", err)
	}
}

func TestAVariableInTheOverrideTakesTheSignIn(t *testing.T) {
	t.Parallel()
	over := "services: {web: {environment: {ISSUER: \"https://mine.example\"}}}\n"
	p, lines := Read(Files{Compose: []byte(signing), Override: []byte(over)}, berlin)
	if spec.Blocked(lines) || !p.SignInTaken() || !strings.Contains(env(t, p.WithSignIn(true), "web"), "ISSUER=https://mine.example") {
		t.Errorf("%+v", lines)
	}
	p, lines = Read(Files{Compose: []byte(signing), Override: []byte("x-popcan-pack: {setup: {signin: !reset }}\n")}, berlin)
	if spec.Blocked(lines) || p.OneSignIn != nil || len(p.Settings) != 1 {
		t.Errorf("the owner took it out: %+v", lines)
	}
}

func TestEachRuleOfASignInIsHeld(t *testing.T) {
	t.Parallel()
	const settings = "    - name: shelf\n"
	for name, x := range map[string]struct {
		old, now string
		code     spec.Code
		at       string
	}{
		"a path that leaves the app":           {"path: /api/me", "path: \"https://other.example/me\"", spec.BadValue, "x-popcan-pack.setup.signin.who.path"},
		"a way back that leaves it":            {"/sub/auth/callback", "\"https://other.example/\"", spec.BadValue, "x-popcan-pack.setup.signin.back[1]"},
		"a way back with a question":           {"/sub/auth/callback", "\"/auth?x=1\"", spec.BadValue, "x-popcan-pack.setup.signin.back[1]"},
		"a form that is no path":               {"form: /login?auto=0", "form: login", spec.BadValue, "x-popcan-pack.setup.signin.form"},
		"the secret in an answer":              {`lacks: ['"issuer":"{issuer}"']`, "lacks: ['{secret}']", spec.SecretHere, "x-popcan-pack.setup.signin.own.lacks[0]"},
		"the password in the browser":          {`session: "{token}"`, `session: "{password}"`, spec.SecretHere, "x-popcan-pack.setup.signin.store.session"},
		"a word in the text for people":        {"A library for", "A {password} for", spec.BadValue, "x-popcan-pack.setup.settings[0].says"},
		"the owner's word in a round":          {`path: "/auth/openid?callback=/login"`, `path: "/auth/{other}"`, spec.UnknownVariable, "x-popcan-pack.setup.signin.round[0].path"},
		"the secret in a round":                {`path: "/auth/openid?callback=/login"`, `path: "/auth/{secret}"`, spec.UnknownVariable, "x-popcan-pack.setup.signin.round[0].path"},
		"the answer before it is there":        {`path: "/auth/openid?callback=/login"`, `path: "{backpath}"`, spec.BadValue, "x-popcan-pack.setup.signin.round[0].path"},
		"a word of the owner in the store":     {`session: "{token}"`, `session: "{other}"`, spec.UnknownVariable, "x-popcan-pack.setup.signin.store.session"},
		"a word of the owner alone in who":     {`path: /api/me, heads: {Authorization: "Bearer {token}"}`, `path: "/api/{other}"`, spec.UnknownVariable, "x-popcan-pack.setup.signin.who.path"},
		"a word of the answer in who":          {`path: /api/me, heads: {Authorization: "Bearer {token}"}`, `path: "/api/{code}"`, spec.UnknownVariable, "x-popcan-pack.setup.signin.who.path"},
		"a step that keeps a word of Popcan":   {"keep: {library:", "keep: {issuer:", spec.BadName, "x-popcan-pack.setup.settings[0].do[0].keep.issuer"},
		"a head kept as one":                   {"leads: page", "leads: address", spec.BadName, "x-popcan-pack.setup.signin.round[2].leads"},
		"no way back":                          {"    back: [/auth/callback, /sub/auth/callback]\n", "", spec.Missing, "x-popcan-pack.setup.signin"},
		"no form":                              {"    form: /login?auto=0\n", "", spec.Missing, "x-popcan-pack.setup.signin"},
		"nothing that asks whether it is on":   {"    still: {method: GET, path: /api/settings, status: 200, has: ['\"issuer\":\"{issuer}\"']}\n", "", spec.Missing, "x-popcan-pack.setup.signin"},
		"accounts, which come later":           {"way: oidc", "way: accounts", spec.BadValue, "x-popcan-pack.setup.signin.way"},
		"a round without Popcan":               {"      - {popcan: \"{to}\"}\n", "", spec.BadValue, "x-popcan-pack.setup.signin.round"},
		"Popcan asked twice":                   {"      - {popcan: \"{to}\"}\n", "      - {popcan: \"{to}\"}\n      - {popcan: \"{to}\"}\n", spec.BadValue, "x-popcan-pack.setup.signin.round"},
		"Popcan asked for the owner":           {"      - {method: PATCH, path: /api/settings, body: '{\"ask\":\"{address}/.popcan/signin\"}', status: 200}", "      - {popcan: \"{to}\"}", spec.BadValue, "x-popcan-pack.setup.signin.renew[0].popcan"},
		"who that keeps nothing":               {"keep: {who:", "keep: {whom:", spec.Missing, "x-popcan-pack.setup.signin.who.keep"},
		"a setting without a check":            {"      check: {method: GET, path: /api/libraries, status: 200, has: ['\"name\":\"Books\"']}\n", "", spec.Missing, "x-popcan-pack.setup.settings[0]"},
		"a name twice":                         {settings, settings + "      says: Another\n      do: [{method: PUT, path: /x, status: 200}]\n      check: {method: GET, path: /x, status: 200}\n" + settings, spec.NameTaken, "x-popcan-pack.setup.settings[1].name"},
		"a text that is too long":              {"A library for", strings.Repeat("A long word ", 20), spec.BadValue, "x-popcan-pack.setup.settings[0].says"},
		"too many steps":                       {"    after:\n", "    after:\n" + strings.Repeat("      - {method: GET, path: /x, status: 200}\n", spec.MaxSignInSteps), spec.TooMuch, "x-popcan-pack.setup.signin"},
		"too many bytes":                       {`'{"register":true}'`, "'" + strings.Repeat("a", spec.MaxSignIn) + "'", spec.TooMuch, "x-popcan-pack.setup.signin"},
		"a program":                            {"      - {method: PATCH, path: /api/settings, body: '{\"register\":true}', status: 200}", "      - {run: {service: web, args: [ls]}}", spec.UnknownLine, "x-popcan-pack.setup.signin.after[0].run"},
		"what comes later":                     {"    way: oidc\n", "    way: oidc\n    fixed: true\n", spec.UnknownLine, "x-popcan-pack.setup.signin.fixed"},
		"an expression without a group":        {"accessToken=([^&]+)", "accessToken=", spec.BadValue, "x-popcan-pack.setup.signin.round[3].keep.token"},
		"two kinds in one step":                {"{popcan: \"{to}\"}", "{popcan: \"{to}\", path: /x}", spec.WrongForm, "x-popcan-pack.setup.signin.round[1]"},
		"a value of Popcan nobody gives":       {"$PopcanSignInIssuer/token", "$PopcanSignInIssue", spec.NotGiven, "x-popcan-pack.setup.signin.set.web.ISSUER"},
		"the sign-in outside of its block":     {"TZ: $TZ", "TZ: $PopcanSignInSecret", spec.NotGiven, "services.web.environment.TZ"},
		"variables for a service nobody has":   {"      web:\n        ISSUER", "      wob:\n        ISSUER", spec.UnknownService, "x-popcan-pack.setup.signin.set.wob"},
		"a scheme that nobody would write new": {"TZ: $TZ", "TZ: $PopcanScheme", spec.Missing, "x-popcan-pack.setup.signin"},
		"an app without a page":                {"  web: {service: web, port: 80}\n", "", spec.NoPage, "x-popcan-pack.setup.signin"},
	} {
		file := strings.Replace(signing, x.old, x.now, 1)
		if file == signing {
			t.Fatal(name, "changes nothing")
		}
		p, lines := Read(Files{Compose: []byte(file)}, berlin)
		if p.App != "" || !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Path == x.at }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
	head, _, _ := strings.Cut(signing, "  signin:")
	many := []string{head + "  settings:"}
	for i := range spec.MaxSettings + 1 {
		many = append(many, "    - {name: s"+strings.Repeat("a", i)+", says: A, do: [{method: PUT, path: /x, status: 200}], check: {method: GET, path: /x, status: 200}}")
	}
	if _, lines := Read(Files{Compose: []byte(strings.Join(many, "\n"))}, berlin); !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == spec.TooMuch && l.Path == "x-popcan-pack.setup.settings" }) {
		t.Errorf("%+v", lines)
	}
}

func TestTheSchemeGoesWithTheAddress(t *testing.T) {
	t.Parallel()
	file := strings.Replace(signing, "TZ: $TZ", "SCHEME: $PopcanScheme\n      URL: $PopcanAddress", 1)
	p, lines := Read(Files{Compose: []byte(file)}, berlin)
	if spec.Blocked(lines) || !slices.Equal(p.Given(), []string{spec.GivenScheme}) || !p.HoldsAddress() {
		t.Errorf("%+v %v", lines, p.Given())
	}
}
