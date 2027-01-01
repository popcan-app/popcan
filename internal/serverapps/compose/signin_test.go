package compose

import (
	"net/http"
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
		"accounts without a way to make one":   {"way: oidc", "way: accounts", spec.Missing, "x-popcan-pack.setup.signin"},
		"what only the other way does":         {"way: oidc", "way: accounts", spec.WrongForm, "x-popcan-pack.setup.signin.round"},
		"another way":                          {"way: oidc", "way: saml", spec.BadValue, "x-popcan-pack.setup.signin.way"},
		"a round without Popcan":               {"      - {popcan: \"{to}\"}\n", "", spec.BadValue, "x-popcan-pack.setup.signin.round"},
		"Popcan asked twice":                   {"      - {popcan: \"{to}\"}\n", "      - {popcan: \"{to}\"}\n      - {popcan: \"{to}\"}\n", spec.BadValue, "x-popcan-pack.setup.signin.round"},
		"Popcan asked for the owner":           {"      - {method: PATCH, path: /api/settings, body: '{\"ask\":\"{address}/.popcan/signin\"}', status: 200}", "      - {popcan: \"{to}\"}", spec.BadValue, "x-popcan-pack.setup.signin.renew[0].popcan"},
		"who that keeps nothing":               {"keep: {who:", "keep: {whom:", spec.Missing, "x-popcan-pack.setup.signin.who.keep"},
		"a setting without a check":            {"      check: {method: GET, path: /api/libraries, status: 200, has: ['\"name\":\"Books\"']}\n", "", spec.Missing, "x-popcan-pack.setup.settings[0]"},
		"a name twice":                         {settings, settings + "      says: Another\n      do: [{method: PUT, path: /x, status: 200}]\n      check: {method: GET, path: /x, status: 200}\n" + settings, spec.NameTaken, "x-popcan-pack.setup.settings[1].name"},
		"a text that is too long":              {"A library for", strings.Repeat("A long word ", 20), spec.BadValue, "x-popcan-pack.setup.settings[0].says"},
		"too many steps":                       {"    after:\n", "    after:\n" + strings.Repeat("      - {method: GET, path: /x, status: 200}\n", spec.MaxSignInSteps), spec.TooMuch, "x-popcan-pack.setup.signin"},
		"too many bytes":                       {`'{"register":true}'`, "'" + strings.Repeat("a", spec.MaxSignIn) + "'", spec.TooMuch, "x-popcan-pack.setup.signin"},
		"an account for each beside it":        {"    after:\n", "    person: [{path: /users, body: '{}'}]\n    after:\n", spec.WrongForm, "x-popcan-pack.setup.signin.person"},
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

const counted = `name: books
services:
  web:
    image: docker.io/example/books:1
  worker:
    image: docker.io/example/worker:1
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets:
    app_key: {make: key}
x-popcan-pack:
  title: Books and more
  setup:
    signin:
      way: accounts
      form: /login
      person:
        - {run: {service: web, user: www-data, args: [./cli/create-user, --user, "{login}", --password-file, /dev/stdin], input: "{password}", exit: [0, 3]}, lacks: [Error], keep: {made: "id=(.+)"}}
        - {method: PUT, path: "/api/users/{made}", heads: {Authorization: "Bearer {token}", X-Password: "{ownerpassword}"}, body: '{"name":"{name}","mail":"{mail}","key":"{app_key}"}'}
    settings:
      - name: links
        says: The address in links
        heads: {Authorization: "Bearer {token}"}
        do:
          - {merge: {path: /api/config, put: /api/config/all, with: '{"server":{"domain":"{address}"}}', when: ['"domain":""', '"domain":"{lastaddress}"']}, has: ['"server"']}
        check: {run: {service: web, args: [occ, get, domain]}, has: ["{address}"]}
`

func TestAccountsForEachAndStepsOfAnyKindAreRead(t *testing.T) {
	t.Parallel()
	p, lines := Read(Files{Compose: []byte(counted)}, berlin)
	if spec.Blocked(lines) || p.OneSignIn == nil || len(p.OneSignIn.Person) != 2 || len(p.Settings) != 1 {
		t.Fatalf("%+v", lines)
	}
	x := p.OneSignIn.Person[0].Run
	if p.OneSignIn.Way != spec.WayAccounts || x.Service != "web" || x.User != "www-data" || len(x.Args) != 5 || x.Input != "{password}" || !slices.Equal(x.Exit, []int{0, 3}) {
		t.Errorf("%+v", x)
	}
	do := p.Settings[0].Do[0]
	if m := do.Merge; do.Method != http.MethodPut || do.Status != 200 || do.Heads["Authorization"] == "" || m.Put != "/api/config/all" || len(m.When) != 2 || m.With != `{"server":{"domain":"{address}"}}` {
		t.Errorf("%+v", do)
	}
	if q := p.Settings[0].Check; !slices.Equal(q.Run.Exit, []int{0}) || q.Heads != nil {
		t.Errorf("%+v", q)
	}
	if p.FollowsAddress() || !slices.Equal(p.RecipeWords(), []string{"token"}) || !slices.Equal(p.SecretWords(), []string{"app_key"}) {
		t.Error(p.FollowsAddress(), p.RecipeWords(), p.SecretWords())
	}
	link := strings.Replace(signing, "    way: oidc\n", "    way: oidc\n    fixed: true\n    link: [{run: {service: web, args: [python3, link.py, \"{login}\", \"{sub}\"]}}]\n", 1)
	p, lines = Read(Files{Compose: []byte(link)}, berlin)
	if spec.Blocked(lines) || !p.OneSignIn.Fixed || len(p.OneSignIn.Link) != 1 {
		t.Errorf("%+v", lines)
	}
}

func TestEachRuleOfTheNewStepsIsHeld(t *testing.T) {
	t.Parallel()
	const (
		person = "x-popcan-pack.setup.signin.person"
		merge  = "x-popcan-pack.setup.settings[0].do[0]"
	)
	for name, x := range map[string]struct {
		old, now string
		code     spec.Code
		at       string
	}{
		"the password where the engine keeps it":         {`"{login}", --pass`, `"{password}", --pass`, spec.SecretHere, person + "[0].run.args[2]"},
		"that of the owner":                              {`"{login}", --pass`, `"{ownerpassword}", --pass`, spec.SecretHere, person + "[0].run.args[2]"},
		"a secret of the app":                            {`"{login}", --pass`, `"{app_key}", --pass`, spec.SecretHere, person + "[0].run.args[2]"},
		"the secret of the client":                       {`"{login}", --pass`, `"{secret}", --pass`, spec.SecretHere, person + "[0].run.args[2]"},
		"a word of the sign-in":                          {`"{login}", --pass`, `"{token}", --pass`, spec.SecretHere, person + "[0].run.args[2]"},
		"a word inside of another":                       {`"{login}", --pass`, `"--as={token}", --pass`, spec.SecretHere, person + "[0].run.args[2]"},
		"a word a step kept":                             {`args: [occ, get, domain]`, `args: [occ, get, "{made}"]`, spec.SecretHere, "x-popcan-pack.setup.settings[0].check.run.args[2]"},
		"a program somebody else names":                  {"[./cli/create-user,", `["{login}",`, spec.BadValue, person + "[0].run.args[0]"},
		"no program":                                     {"args: [occ, get, domain]", "args: []", spec.Missing, "x-popcan-pack.setup.settings[0].check.run"},
		"too many words":                                 {"[occ, get, domain]", "[" + strings.Repeat("a, ", spec.MaxRunArgs) + "a]", spec.TooMuch, "x-popcan-pack.setup.settings[0].check.run.args"},
		"a service nobody has":                           {"service: web, user", "service: wob, user", spec.UnknownService, person + "[0].run.service"},
		"a user that is none":                            {"user: www-data", `user: "www data"`, spec.BadName, person + "[0].run.user"},
		"a name inside a script":                         {`[./cli/create-user, --user, "{login}"`, `[sh, -ec, "add {login}"`, spec.BadValue, person + "[0].run.args[2]"},
		"a name inside a script, and an option after it": {`[./cli/create-user, --user, "{login}"`, `[/bin/sh, -cx, "add {login}"`, spec.BadValue, person + "[0].run.args[2]"},
		"a name inside a script behind more options":     {`[./cli/create-user, --user, "{login}"`, `[busybox, sh, -c, -x, "add {login}"`, spec.BadValue, person + "[0].run.args[4]"},
		"a name inside a script of another language":     {`[./cli/create-user, --user, "{login}"`, `[/usr/bin/php8.4, -r, "add('{login}');"`, spec.BadValue, person + "[0].run.args[2]"},
		"a code that is none":                            {"exit: [0, 3]", "exit: [0, 300]", spec.AboveLimit, person + "[0].run.exit[1]"},
		"a program with a path":                          {"lacks: [Error]", "path: /x", spec.WrongForm, person + "[0]"},
		"a program with heads":                           {"lacks: [Error]", "heads: {A: b}", spec.WrongForm, person + "[0]"},
		"a shell":                                        {"user: www-data", "shell: true", spec.UnknownLine, person + "[0].run.shell"},
		"the password in an answer":                      {"lacks: [Error]", `lacks: ["{password}"]`, spec.SecretHere, person + "[0].lacks[0]"},
		"the name of a person in a setting":              {"domain\":\"{address}", "domain\":\"{name}", spec.UnknownVariable, merge + ".merge.with"},
		"the password of the owner by another name":      {"domain\":\"{address}", "domain\":\"{ownerpassword}", spec.UnknownVariable, merge + ".merge.with"},
		"a document that is none":                        {`with: '{"server":{"domain":"{address}"}}'`, `with: '{"server":'`, spec.BadValue, merge + ".merge.with"},
		"a word outside of a text of the document":       {`{"domain":"{address}"}`, `{"domain":{address}}`, spec.BadValue, merge + ".merge.with"},
		"a list in place of a document":                  {`with: '{"server":{"domain":"{address}"}}'`, `with: '["{address}"]'`, spec.BadValue, merge + ".merge.with"},
		"a document elsewhere":                           {"path: /api/config,", "path: \"https://other.example/\",", spec.BadValue, merge + ".merge.path"},
		"a document sent elsewhere":                      {"put: /api/config/all", "put: \"//\\\\other.example\"", spec.BadValue, merge + ".merge.put"},
		"a secret asked of a document":                   {`'"domain":""'`, `"{app_key}"`, spec.SecretHere, merge + ".merge.when[0]"},
		"a document and a body":                          {`has: ['"server"']`, `body: x`, spec.WrongForm, merge},
		"a document that is got":                         {`has: ['"server"']`, `method: GET`, spec.BadValue, merge},
		"a question that changes a document":             {"check: {run: {service: web, args: [occ, get, domain]}", "check: {merge: {path: /x, with: '{}'}", spec.WrongForm, "x-popcan-pack.setup.settings[0].check"},
		"a program for everybody the app does not know":  {"      way: accounts\n", "      way: accounts\n      set: {web: {A: b}}\n", spec.WrongForm, "x-popcan-pack.setup.signin.set"},
	} {
		file := strings.Replace(counted, x.old, x.now, 1)
		if file == counted {
			t.Fatal(name, "changes nothing")
		}
		p, lines := Read(Files{Compose: []byte(file)}, berlin)
		if p.App != "" || !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Path == x.at }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
	for name, step := range map[string]string{
		"a program in a round":                    "{run: {service: web, args: [ls]}}",
		"a document in a round":                   "{merge: {path: /x, with: '{}'}}",
		"the password of whose account is joined": "",
	} {
		file, at := strings.Replace(signing, "      - {popcan: \"{to}\"}\n", "      - {popcan: \"{to}\"}\n      - "+step+"\n", 1), "x-popcan-pack.setup.signin.round[2]"
		code := spec.WrongForm
		if step == "" {
			file = strings.Replace(signing, "    way: oidc\n", "    way: oidc\n    link: [{path: /x, body: '{\"a\":\"{password}\"}'}]\n", 1)
			at, code = "x-popcan-pack.setup.signin.link[0].body", spec.UnknownVariable
		}
		if _, lines := Read(Files{Compose: []byte(file)}, berlin); !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == code && l.Path == at }) {
			t.Errorf("%s: %+v", name, lines)
		}
	}
}

func TestASettingWithAProgramOfAPartThatIsOffIsLeftOut(t *testing.T) {
	t.Parallel()
	file := strings.Replace(counted, "x-popcan:\n", "x-popcan:\n  parts: {worker: {name: More, text: Works along.}}\n", 1)
	file = strings.Replace(file, "worker:1\n", "worker:1\n    profiles: [worker]\n", 1)
	file = strings.Replace(file, "check: {run: {service: web", "check: {run: {service: worker", 1)
	for on, want := range map[bool]int{true: 1, false: 0} {
		over, err := SetChoices(nil, map[string]bool{"worker": on}, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, lines := Read(Files{Compose: []byte(file), Override: over}, berlin)
		if spec.Blocked(lines) || len(p.Settings) != want {
			t.Errorf("%v: %d settings, %+v", on, len(p.Settings), lines)
		}
	}
}
