package asks

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/inbox"
)

func (e env) rules(m map[string]Level) {
	e.d.Rule = func(_ context.Context, app string, act Act) (Level, error) {
		l, ok := m[app+" "+string(act)]
		if ok && l == "broken" {
			return "", errors.New("storage")
		}
		return l, nil
	}
}

func confirm(act Act, apps ...string) Request {
	return Request{Kind: KindConfirm, Action: "x", Title: "Do it", Apps: apps, Acts: []Act{act}}
}

func TestAppRulesComeBeforeTheSwitches(t *testing.T) {
	const a, b = "com.example.a", "com.example.b"
	inPay := func(r Request) Request { r.Apps, r.Acts = []string{a}, []Act{Pay}; return r }
	for name, tc := range map[string]struct {
		rules     map[string]Level
		policy    agentpolicy.Policy
		onlyOwner bool
		req       Request
		want      string
	}{
		"nothing set, the switch is on":               {nil, alone(), false, confirm(Send, a), StatusAllowed},
		"nothing set, the switch is off":              {nil, *asksFirst(), false, confirm(Send, a), StatusPending},
		"never beats the switch":                      {map[string]Level{a + " send": Never}, alone(), false, confirm(Send, a), StatusDenied},
		"ask beats the switch":                        {map[string]Level{a + " send": AskMe}, alone(), false, confirm(Send, a), StatusPending},
		"allow in the app does not loosen the answer": {map[string]Level{a + " send": Allow}, *asksFirst(), false, confirm(Send, a), StatusPending},
		"allow covers only its act":                   {map[string]Level{a + " send": Allow}, *asksFirst(), false, confirm(Delete, a), StatusPending},
		"allow in one app does not cover the other":   {map[string]Level{a + " send": Allow}, *asksFirst(), false, confirm(Send, a, b), StatusPending},
		"the strictest app decides":                   {map[string]Level{a + " send": Allow, b + " send": Never}, alone(), false, confirm(Send, a, b), StatusDenied},
		"allow does not cover a client's chat":        {map[string]Level{a + " send": Allow}, alone(), true, confirm(Send, a), StatusPending},
		"a rule that cannot be read asks":             {map[string]Level{a + " send": "broken"}, alone(), false, confirm(Send, a), StatusPending},
		"a payment is not allowed past its switch":    {map[string]Level{a + " pay": Allow}, alone(), false, inPay(pay("1", "EUR", "Shop")), StatusPending},
		"a payment is not allowed past the limit":     {map[string]Level{a + " pay": Allow}, pays(*asksFirst(), 5, 1000), false, inPay(pay("6", "EUR", "Shop")), StatusPending},
		"a payment within the limits":                 {map[string]Level{a + " pay": Allow}, pays(*asksFirst(), 5, 1000), false, inPay(pay("5", "EUR", "Shop")), StatusAllowed},
		"a payment is asked in this app":              {map[string]Level{a + " pay": AskMe}, pays(*asksFirst(), 1000, 1000), false, inPay(pay("1", "EUR", "Shop")), StatusPending},
		"a payment never goes out of this app":        {map[string]Level{a + " pay": Never}, pays(*asksFirst(), 1000, 1000), false, inPay(pay("1", "EUR", "Shop")), StatusDenied},
		"a question is not a step in the app":         {map[string]Level{a + " open": Never}, *asksFirst(), false, Request{Kind: KindQuestion, Title: "Size?", Options: []string{"M"}, Apps: []string{a}, Acts: []Act{Open}}, StatusPending},
		"a request without apps follows the switch":   {map[string]Level{a + " send": Never}, alone(), false, confirm(Send), StatusAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.rules(tc.rules)
			*e.policy = tc.policy
			c := runOf("run_1", "")
			c.OnlyOwner = tc.onlyOwner
			if got := e.req(t, c, tc.req); got.Status != tc.want {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestAnAppRuleDoesNotLoosenTheSendingLimit(t *testing.T) {
	e := setup(t)
	e.rules(map[string]Level{"com.example.a send": Allow})
	*e.policy = alone()
	r := confirm(Send, "com.example.a")
	r.Limit = &askform.AskLimit{Channel: askform.ChannelSMS, Period: askform.PeriodDay, Used: 5, Limit: 5, Count: 1}
	if got := e.req(t, runOf("run_1", ""), r); got.Status != StatusPending {
		t.Fatalf("%+v", got)
	}
}

func TestAskMeTakesNoStandingGrant(t *testing.T) {
	e := setup(t)
	r := confirm(Send, "com.example.a")
	r.Grant = "shop:send"
	a := e.req(t, runOf("run_1", ""), r)
	e.decide(t, a, inbox.AllowAlways)
	if got := e.req(t, runOf("run_2", ""), r); got.Status != StatusAllowed {
		t.Fatalf("%+v", got)
	}
	e.rules(map[string]Level{"com.example.a send": AskMe})
	if got := e.req(t, runOf("run_3", ""), r); got.Status != StatusPending {
		t.Fatalf("%+v", got)
	}
}

func TestNeverBeatsAnEarlierYes(t *testing.T) {
	e := setup(t)
	r := confirm(Delete, "com.example.a")
	e.decide(t, e.req(t, runOf("run_1", ""), r), inbox.AllowOnce)
	e.rules(map[string]Level{"com.example.a delete": Never})
	if got := e.req(t, runOf("run_2", "run_1"), r); got.Status != StatusDenied {
		t.Fatalf("%+v", got)
	}
}

func TestEnteringAnApp(t *testing.T) {
	const app = "com.example.a"
	e := setup(t)
	*e.policy = alone()
	chat := Caller{Key: "agent:builtin", Label: "Popcan", Chat: "chat_1"}
	enter := func(c Caller) Ask {
		t.Helper()
		a, err := e.Enter(t.Context(), c, app, "Notes", Open)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := enter(chat); a.Status != StatusAllowed || a.Item != "" {
		t.Fatalf("%+v", a)
	}
	e.rules(map[string]Level{app + " open": AskMe})
	a := enter(chat)
	if a.Status != StatusPending || a.App != app {
		t.Fatalf("%+v", a)
	}
	if again := enter(chat); again.ID != a.ID {
		t.Fatal("asked twice")
	}
	e.decide(t, a, inbox.AllowOnce)
	for range 3 {
		if a := enter(chat); a.Status != StatusAllowed {
			t.Fatalf("%+v", a)
		}
	}
	other := chat
	other.Chat = "chat_2"
	if a := enter(other); a.Status != StatusPending {
		t.Fatal("the yes of one chat opened another")
	}
	*e.now = e.now.Add(Fresh + 1e9)
	if a := enter(chat); a.Status != StatusPending {
		t.Fatal("the yes did not run out")
	}
	run := enter(runOf("run_1", ""))
	e.decide(t, run, inbox.AllowOnce)
	if a := enter(runOf("run_2", "run_1")); a.Status != StatusAllowed || a.Run != "run_2" {
		t.Fatalf("%+v", a)
	}
	if a := enter(runOf("run_2", "run_1")); a.Status != StatusAllowed {
		t.Fatalf("%+v", a)
	}
	e.rules(map[string]Level{app + " open": Never})
	if a := enter(chat); a.Status != StatusDenied {
		t.Fatalf("%+v", a)
	}
}

func TestWhatTheRulesComeTo(t *testing.T) {
	e := setup(t)
	e.rules(map[string]Level{"com.example.a pay": Allow, "com.example.a send": Never})
	line := func(act Act) AppRule {
		t.Helper()
		rs, err := e.AppRules(t.Context(), "com.example.a")
		if err != nil || len(rs) != len(Acts) {
			t.Fatal(rs, err)
		}
		for _, r := range rs {
			if r.Act == act {
				return r
			}
		}
		return AppRule{}
	}
	if r := line(Pay); r.Effective != AskMe || r.Why != WhyDefault || r.Complete || len(r.Gaps) != 1 || slices.Contains(r.Choices, Allow) {
		t.Fatalf("%+v", r)
	}
	*e.policy = pays(*asksFirst(), 5, 50)
	if r := line(Pay); r.Effective != Allow || r.Why != WhyLimits || !slices.Contains(r.Choices, Allow) {
		t.Fatalf("%+v", r)
	}
	if r := line(Open); r.Effective != Allow || !r.Complete || r.Why != WhyDefault {
		t.Fatalf("%+v", r)
	}
	if r := line(Send); r.Effective != Never || r.Complete {
		t.Fatalf("%+v", r)
	}
	if r := line(Delete); r.Effective != AskMe {
		t.Fatalf("%+v", r)
	}
	*e.policy = alone()
	if r := line(Delete); r.Effective != Allow {
		t.Fatalf("%+v", r)
	}
}
