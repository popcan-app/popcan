package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
)

const ruledApp = "com.example.shop"

func (e *signInEnv) rule(act asks.Act, l asks.Level) {
	e.t.Helper()
	if err := e.a.Apps.Set(e.t.Context(), ruledApp, apppolicy.Rules{act: l}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *signInEnv) ranShop(fn string, confirmed string) runs.SkillRun {
	e.t.Helper()
	req := runs.Request{Ref: "com-example-shop#" + fn, Caller: skillsOwner, CallerLabel: "You", Confirmed: confirmed}
	if fn == "pay" {
		req.Params = mustJSON(map[string]any{"amount": 5, "size": "M"})
	}
	r, err := e.a.Agents.Runs.Submit(e.t.Context(), req)
	if err == nil {
		r, err = e.a.Agents.Runs.Wait(e.t.Context(), r.ID, 20*time.Second)
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *signInEnv) allow(run string) {
	e.t.Helper()
	asked := e.a.Surfaces.Asks.OfRun(e.t.Context(), run)
	if len(asked) != 1 || asked[0].App != ruledApp {
		e.t.Fatalf("%+v", asked)
	}
	it, err := e.a.Surfaces.Inbox.Get(e.t.Context(), asked[0].Item)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.a.Surfaces.Inbox.Decide(e.t.Context(), it.ID, it.Nonce, inbox.AllowOnce); err != nil {
		e.t.Fatal(err)
	}
}

func TestAnAppsRulesHoldForSkillRuns(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	e.set("approvals.pays", "true")
	if r := e.ranShop("pay", ""); r.Status != runs.StatusDone {
		t.Fatalf("%+v", r)
	}
	e.rule(asks.Pay, asks.Never)
	sk, err := e.a.Agents.Skills.Get(t.Context(), "com-example-shop")
	if err != nil {
		t.Fatal(err)
	}
	if r := e.ranShop("pay", sk.TreeHash); r.Status != runs.StatusFailed || e.taps() != 1 {
		t.Fatalf("a payment went past never: %+v, %d taps", r, e.taps())
	}
	e.rule(asks.Pay, asks.AskMe)
	r := e.ranShop("pay", "")
	if r.Status != runs.StatusWaiting || e.taps() != 1 {
		t.Fatalf("%+v", r)
	}
	e.allow(r.ID)
	if r := e.ended(r.ID); r.Status != runs.StatusDone || e.taps() != 2 {
		t.Fatalf("%+v, %d taps", r, e.taps())
	}
	e.rule(asks.Delete, asks.Never)
	if r := e.ranShop("drop", ""); r.Status != runs.StatusFailed || e.taps() != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestAskingBeforeAnAppIsUsed(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	e.rule(asks.Open, asks.AskMe)
	r := e.ranShop("drop", "")
	if r.Status != runs.StatusWaiting || e.taps() != 0 {
		t.Fatalf("%+v", r)
	}
	e.allow(r.ID)
	if r := e.ended(r.ID); r.Status != runs.StatusDone || e.taps() != 1 {
		t.Fatalf("%+v, %d taps", r, e.taps())
	}
}

func TestATokenCannotChangeWhatAgentsMayDo(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, e.srv.URL+"/api/v1/device/apps/"+ruledApp+"/policy", strings.NewReader(`{"agents":false}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatal(res.StatusCode)
	}
}
