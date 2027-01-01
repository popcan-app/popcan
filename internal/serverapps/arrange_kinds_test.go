package serverapps_test

import (
	"bytes"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

const document = `
  settings:
    - name: links
      says: The address for links
      heads: {Authorization: "Bearer {token}"}
      there: {path: /conf, has: [nothing of the kind]}
      do: [{merge: {path: /conf, with: '{"server":{"domain":"{address}","old":null}}', when: ['"domain":""', '"domain":"{lastaddress}"']}}]
      check: {path: /conf, has: ['"domain":"']}
`

const told = `
  settings:
    - name: zone
      says: The time zone
      there: {run: {service: web, args: [occ, get, zone]}, has: [zone], lacks: [none]}
      do: [{run: {service: web, user: www-data, args: [occ, set, zone, "{tz}"], exit: [0, 3]}}]
      check: {run: {service: web, args: [occ, get, zone]}, has: ["zone={tz}"]}
`

// occ is a program that keeps the time zone.
type occ struct {
	mu   sync.Mutex
	zone string
	// says stands in for what it answers to get, sets for what it answers to set.
	says *run.Result
	sets func() (run.Result, error)
}

func (o *occ) does(c run.Command) (run.Result, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case c.Args[1] == "set" && o.sets != nil:
		return o.sets()
	case c.Args[1] == "set":
		o.zone = c.Args[3]
		return run.Result{Exit: 3}, nil
	case o.says != nil:
		return *o.says, nil
	case o.zone == "":
		return run.Result{Exit: 1, Out: "no such value"}, nil
	}
	return run.Result{Out: "zone=" + o.zone}, nil
}

func TestADocumentIsChangedAndNothingElseInIt(t *testing.T) {
	t.Parallel()
	const before = `{"big":12345678901234567890,"form":"{login} <b>{token}</b>","server":{"domain":"","old":1,"kept":[1,2]}}`
	for name, x := range map[string]struct{ conf, want string }{
		"an empty one":       {before, `{"big":12345678901234567890,"form":"{login} <b>{token}</b>","server":{"domain":"` + demoAt + `","kept":[1,2]}}` + "\n"},
		"one of the owner":   {`{"server":{"domain":"https://mine.example","old":1}}`, `{"server":{"domain":"https://mine.example","old":1}}`},
		"another form of it": {`[{"domain":""}]`, `[{"domain":""}]`},
	} {
		a := arranges(t, document)
		a.l.change(func() { a.l.conf = x.conf })
		if _, err := a.m.ArrangeFrom(t.Context(), "demo", serverapps.StepAccount, true); (err != nil) != (x.conf[0] == '[') {
			t.Error(name, err)
		}
		if a.l.conf != x.want || (a.l.times("PUT /conf") > 0) != (x.conf != x.want) {
			t.Errorf("%s: %s", name, a.l.conf)
		}
	}
}

func TestASettingIsMadeByAProgram(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		o     *occ
		want  serverapps.ServerAppSettingState
		bad   bool
		calls int
	}{
		"a new one":                              {&occ{}, done, false, 3},
		"one of the owner":                       {&occ{zone: "Mars"}, yours, false, 1},
		"no program of that name":                {&occ{says: &run.Result{Exit: run.NoProgram}}, wanted, true, 1},
		"a program that was ended":               {&occ{says: &run.Result{Exit: 137, Out: "zone"}}, wanted, true, 1},
		"too much to say what is not there":      {&occ{says: &run.Result{Out: "zone", More: true}}, wanted, true, 1},
		"a program that fails":                   {&occ{sets: func() (run.Result, error) { return run.Result{Exit: 1, Out: "a secret"}, nil }}, failed, true, 2},
		"an engine that is gone, and no setting": {&occ{sets: func() (run.Result, error) { return run.Result{}, run.ErrUnavailable }}, failed, true, 3},
	} {
		log := &bytes.Buffer{}
		a := arrangesWith(t, told, func(r *rig) { r.unfollowed, r.log = true, log })
		a.box.Programs("demo", x.o.does)
		if _, err := a.m.ArrangeFrom(t.Context(), "demo", serverapps.StepAccount, true); (err != nil) != x.bad {
			t.Error(name, err)
		}
		a.is("", "", x.want)
		if n := len(a.box.Did("demo")); n != x.calls {
			t.Errorf("%s: %d programs %+v", name, n, a.box.Did("demo"))
		}
		if strings.Contains(log.String(), "a secret") {
			t.Error(name, "what a program printed is in the log")
		}
	}
}

func TestALateProgramThatDidItsWorkIsNotRunAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, told)
	o, sets := &occ{}, 0
	o.sets = func() (run.Result, error) { sets++; o.zone = "UTC"; return run.Result{}, run.ErrLate }
	a.box.Programs("demo", o.does)
	a.arrange(true)
	a.is("", "", done)
	a.arrange(false)
	if sets != 1 {
		t.Error("it ran", sets, "times")
	}
}

func TestAWordIsNoOptionOfAProgram(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(forEach, `      - {path: /users,`, "      - {run: {service: web, args: [add, \"{name}\"]}}\n      - {path: /users,", 1))
	a.arrange(true)
	a.invited("ben", "--admin")
	a.box.Programs("demo", func(run.Command) (run.Result, error) { return run.Result{}, nil })
	if _, err := a.comes("ben"); err == nil || len(a.box.Did("demo")) != 0 {
		t.Error(err, a.box.Did("demo"))
	}
}

func TestAProgramGetsATextOfJSONWhole(t *testing.T) {
	t.Parallel()
	a := arranges(t, `
  signin:
    way: accounts
    person: [{run: {service: web, args: [add], input: '{"full":"{name}","login":"{login}"}'}}]
`)
	a.arrange(true)
	a.invited("ben", `B","admin":"yes`)
	a.box.Programs("demo", func(run.Command) (run.Result, error) { return run.Result{}, nil })
	_, _ = a.comes("ben")
	if all := a.box.Did("demo"); len(all) != 1 || all[0].Input != `{"full":"B\",\"admin\":\"yes","login":"ben"}` {
		t.Errorf("%+v", all)
	}
}

func TestAnAppThatJoinsNobodyIsToldWhoIsWho(t *testing.T) {
	t.Parallel()
	linked := strings.NewReplacer(`"byName":true`, `"byName":false`, "    round:\n", "    fixed: true\n    link: [{run: {service: web, args: [link, \"{login}\", \"{sub}\"]}}]\n    round:\n").Replace(oneSignIn)
	a := arranges(t, linked)
	a.l.change(func() {
		a.l.open = false
		a.l.add("owner", "mine", "")
		a.l.add("anna", "of anna", "")
		a.l.add("carl", "of carl", "")
	})
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "owner", Password: "mine"}))
	a.member("anna", "anna", "of anna")
	a.member("carl", "carl", "of carl")
	a.box.Programs("demo", func(c run.Command) (run.Result, error) {
		if c.Args[1] == "carl" {
			return run.Result{Exit: 1}, nil
		}
		a.l.change(func() { a.l.first(func(x *account) bool { return x.name == c.Args[1] }).sub = c.Args[2] })
		return run.Result{}, nil
	})
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	if s := a.now(); !slices.Equal(s.NotJoined, []string{"carl"}) || a.l.accounts[0].sub != "sub-" || a.l.accounts[1].sub != "sub-anna" || len(a.l.accounts) != 3 {
		t.Errorf("%+v %+v", s, a.l.accounts[1])
	}
	if p, err := a.m.SignInOf(t.Context(), "demo"); err != nil || !p.Fixed || !p.On {
		t.Errorf("%+v %v", p, err)
	}
}

func TestALinkThatFailsKeepsTheDoorShut(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(oneSignIn, "    round:\n", "    link: [{run: {service: web, args: [link, \"{login}\", \"{sub}\"]}}]\n    round:\n", 1))
	a.refused(serverapps.StepSettings)
	a.is(serverapps.OneSignInFails, serverapps.CodeOneRefused)
	a.isOpen(false)
}

func TestNobodyIsJoinedWithAnAccountWhosePasswordTheyDoNotHave(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(oneSignIn, "    round:\n", "    link: [{run: {service: web, args: [link, \"{login}\", \"{sub}\"]}}]\n    round:\n", 1))
	a.l.change(func() {
		a.l.open = false
		a.l.add("owner", "mine", "")
		a.l.add("boss", "of the boss", "")
	})
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "owner", Password: "mine"}))
	a.member("anna", "boss", "a guess")
	a.box.Programs("demo", func(c run.Command) (run.Result, error) {
		a.l.change(func() { a.l.first(func(x *account) bool { return x.name == c.Args[1] }).sub = c.Args[2] })
		return run.Result{}, nil
	})
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	if s := a.now(); a.l.accounts[1].sub != "" || !slices.Equal(s.NotJoined, []string{"anna"}) {
		t.Errorf("%+v %+v", s, a.l.accounts[1])
	}
}

func TestAnEmptyWordIsInNoDocument(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(document, `when: ['"domain":""', '"domain":"{lastaddress}"']`, `when: ["{lastaddress}"]`, 1))
	const his = `{"server":{"domain":"https://mine.example"}}`
	a.l.change(func() { a.l.conf = his })
	a.arrange(true)
	if a.l.conf != his {
		t.Error(a.l.conf)
	}
}

func TestADocumentThatIsNoneIsNotLeftAsItIs(t *testing.T) {
	t.Parallel()
	a := arranges(t, strings.Replace(document, `has: ['"domain":"']}`+"\n", `has: [x]}`+"\n", 1))
	a.l.change(func() { a.l.conf = `{"x":"cut of` })
	if _, err := a.m.ArrangeFrom(t.Context(), "demo", serverapps.StepAccount, true); err == nil {
		t.Error("a document that was cut off passed")
	}
	a.is("", "", failed)
}
