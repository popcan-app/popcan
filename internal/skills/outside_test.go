package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const outsideSkill = `import { fn, kv, codes, signin, sms, mail, hooks, ask, devices } from "popcan"
export const meta = { name: "Shop", app: "com.example.shop", hosts: ["library.example.com"] }
export const search = fn({ why: "Search", needs: ["kv"] }, () => "found")
export const other = fn({ why: "Other", needs: ["kv"] }, () => "other")
export const code = fn({ why: "Read a code", needs: ["codes"] }, () => "123456")
export const heard = fn({ why: "Hear", needs: ["notifications"] }, () => "all")
export const shell = fn({ why: "Shell", needs: ["devices.shell"] }, () => "root")
const N = ["devices.control", "apps:com.example.shop"]
const go = () => { const p = signin.request({ app: "com.example.shop", fields: ["password"], reason: "To read" }); signin.fill(p.reference, "password") ; return "in" }
export const quiet = fn({ why: "Read", mutates: true, needs: N }, go)
export const enter = fn({ why: "Sign in", mutates: true, risk: ["signsIn"], needs: N }, go)
export const sly = fn({ why: "Sign in", mutates: true, risk: ["signsIn"], needs: N }, () => ask.harmless(go))
export const waitsMail = fn({ why: "Wait", needs: ["mail"] }, () => hooks.waitMail({ from: "news@example.com" }).text)
`

type arrival struct{}

func (arrival) Await(context.Context, skills.CommCaller, skills.Await) (hooks.Event, error) {
	return hooks.Event{ID: "m1", Text: "your code is 123456"}, nil
}

type anySignIn struct{ filled *int }

func (anySignIn) Request(_ context.Context, _ skills.SignInCaller, r skills.SignInAsk) (skills.SignInGiven, error) {
	return skills.SignInGiven{Reference: "stash:x", Fields: r.Fields}, nil
}

func (s anySignIn) Fill(context.Context, skills.SignInCaller, skills.SignInFill) (skills.SignInFilled, error) {
	*s.filled++
	return skills.SignInFilled{}, nil
}

func outsideService(t *testing.T, o *owns, filled *int) *skills.Service {
	t.Helper()
	svc := askService(t, o, func(d *skills.Deps) {
		dev := fake.New()
		d.Devices, d.Arrivals, d.SignIns = dev, arrival{}, anySignIn{filled}
	})
	if _, err := svc.Save(t.Context(), "com-example-shop", scripthost.Files{"index.ts": outsideSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, svc, "com-example-shop")
	return svc
}

func anyRights() skills.FunctionRights {
	return skills.FunctionRights{
		Needs: append([]string{"apps:com.example.shop"}, skills.Needs...), Hosts: []string{"library.example.com"}, Risk: []string{"signsIn"}, Mutates: true,
	}
}

func TestACallerFromOutsideHasItsListAndNothingElse(t *testing.T) {
	t.Parallel()
	filled := 0
	svc := outsideService(t, &owns{}, &filled)
	yes := func(string) bool { return true }
	search := skills.FunctionRights{Needs: []string{"kv"}, Hosts: []string{"library.example.com"}}
	list := map[string]skills.FunctionRights{"com-example-shop#search": search}
	for name, tc := range map[string]struct {
		c   skills.Caller
		fn  string
		h   skills.Hooks
		err error
	}{
		"a listed function":              {skills.Caller{Kind: skills.CallerService, ID: "k", Allow: yes, List: list}, "search", skills.Hooks{}, nil},
		"a skill listed for a visitor":   {skills.Caller{Kind: skills.CallerVisitor, ID: "p", List: list}, "search", skills.Hooks{}, skills.ErrDenied},
		"no list at all":                 {skills.Caller{Kind: skills.CallerService, ID: "k"}, "search", skills.Hooks{}, skills.ErrDenied},
		"a visitor without a list":       {skills.Caller{Kind: skills.CallerVisitor, ID: "p", Allow: yes}, "search", skills.Hooks{}, skills.ErrDenied},
		"an approved one off the list":   {skills.Caller{Kind: skills.CallerService, ID: "k", Allow: yes, List: list}, "other", skills.Hooks{}, skills.ErrDenied},
		"a made up one":                  {skills.Caller{Kind: skills.CallerService, ID: "k", Allow: yes, List: list}, "nope", skills.Hooks{}, skills.ErrDenied},
		"a draft":                        {skills.Caller{Kind: skills.CallerService, ID: "k", Allow: yes, List: list}, "search", skills.Hooks{Draft: true}, skills.ErrDenied},
		"rights nobody accepted":         {skills.Caller{Kind: skills.CallerService, ID: "k", List: map[string]skills.FunctionRights{"com-example-shop#search": {Hosts: search.Hosts}}}, "search", skills.Hooks{}, skills.ErrNewRights},
		"a host nobody accepted":         {skills.Caller{Kind: skills.CallerService, ID: "k", List: map[string]skills.FunctionRights{"com-example-shop#search": {Needs: search.Needs}}}, "search", skills.Hooks{}, skills.ErrNewRights},
		"one-time codes, accepted":       {skills.Caller{Kind: skills.CallerService, ID: "k", List: map[string]skills.FunctionRights{"com-example-shop#code": anyRights()}}, "code", skills.Hooks{}, skills.ErrDenied},
		"notifications, accepted":        {skills.Caller{Kind: skills.CallerService, ID: "k", List: map[string]skills.FunctionRights{"com-example-shop#heard": anyRights()}}, "heard", skills.Hooks{}, skills.ErrDenied},
		"a shell, accepted":              {skills.Caller{Kind: skills.CallerVisitor, ID: "p", List: map[string]skills.FunctionRights{"com-example-shop#shell": anyRights()}}, "shell", skills.Hooks{}, skills.ErrDenied},
		"waiting for a mail with a code": {skills.Caller{Kind: skills.CallerService, ID: "k", List: map[string]skills.FunctionRights{"com-example-shop#waitsMail": anyRights()}}, "waitsMail", skills.Hooks{}, scripthost.ErrCapability},
		"a token needs no list":          {skills.Caller{Kind: "token", ID: "t", Allow: yes}, "other", skills.Hooks{}, nil},
	} {
		out, err := svc.Call(t.Context(), tc.c, "com-example-shop#"+tc.fn, nil, tc.h)
		if (tc.err == nil) != (err == nil) || !errors.Is(err, tc.err) {
			t.Errorf("%s: %s %v", name, out, err)
		}
	}
}

func TestASignInForACallerFromOutsideAsksEachTime(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fn     string
		kind   string
		answer error
		asked  int
		filled int
		err    error
	}{
		"it says so and the owner agrees":    {"enter", skills.CallerService, nil, 1, 1, nil},
		"it waits for the owner":             {"enter", skills.CallerService, skills.ErrWaiting, 1, 0, skills.ErrWaiting},
		"calling it harmless does not help":  {"sly", skills.CallerService, skills.ErrWaiting, 1, 0, skills.ErrWaiting},
		"it does not say so":                 {"quiet", skills.CallerService, nil, 0, 0, scripthost.ErrScript},
		"other callers keep what they could": {"quiet", "token", nil, 0, 1, nil},
	} {
		filled := 0
		o := &owns{values: "null"}
		if tc.answer != nil {
			o.answers = map[string]error{"confirm": tc.answer}
		}
		svc := outsideService(t, o, &filled)
		c := skills.Caller{Kind: tc.kind, ID: "k", Allow: func(string) bool { return true }, List: map[string]skills.FunctionRights{"com-example-shop#" + tc.fn: anyRights()}}
		out, err := svc.Call(t.Context(), c, "com-example-shop#"+tc.fn, nil, skills.Hooks{RunID: "run_1"})
		if (tc.err == nil) != (err == nil) || !errors.Is(err, tc.err) || len(o.asked) != tc.asked || filled != tc.filled {
			t.Errorf("%s: %s %v asked %+v filled %d", name, out, err, o.asked, filled)
		}
		if tc.asked == 1 && o.asked[0].Text != "This run signs in." {
			t.Errorf("%s: %q", name, o.asked[0].Text)
		}
	}
}

func TestAnOfferIsAnApprovedFunctionWithWhatItMayDo(t *testing.T) {
	t.Parallel()
	filled := 0
	svc := outsideService(t, &owns{}, &filled)
	g, err := svc.Offer(t.Context(), "com-example-shop#enter")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(g.Rights()); string(b) != `{"needs":["apps:com.example.shop","devices.control"],"hosts":["library.example.com"],"risk":["signsIn"],"mutates":true}` {
		t.Fatalf("%s", b)
	}
	if more := (skills.FunctionRights{Needs: []string{"devices.control"}}).Beyond(g.Rights()); len(more) != 4 {
		t.Fatal(more)
	}
	if _, err := svc.Offer(t.Context(), "com-example-shop#code"); !errors.Is(err, skills.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := svc.Save(t.Context(), "com-example-shop", scripthost.Files{"index.ts": outsideSkill + "\n// changed"}, "Change", "Agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Offer(t.Context(), "com-example-shop#search"); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatal(err)
	}
}
