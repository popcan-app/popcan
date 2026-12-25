package calls

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

func waiting(t *testing.T, in WaitInput, who ForTask) (*env, SipTrunk, CallWait, chan WaitCode) {
	t.Helper()
	e := setup(t)
	codes := make(chan WaitCode, 8)
	e.svc.waitCode = func(_ context.Context, c WaitCode) { codes <- c }
	tr := e.trunk(t, SipTrunkInput{})
	in.Line = tr.Line
	w, err := e.svc.OpenWait(t.Context(), in, who)
	if err != nil {
		t.Fatal(err)
	}
	return e, tr, w, codes
}

func none(t *testing.T, codes chan WaitCode) {
	t.Helper()
	select {
	case c := <-codes:
		t.Fatalf("a code went to %s", c.Work)
	default:
	}
}

func TestTheNumberOfAMissedCallIsTheTasksCode(t *testing.T) {
	t.Parallel()
	e, tr, w, codes := waiting(t, WaitInput{Mode: "number"}, ForTask{Work: "w_1", App: "com.example.shop", Site: "Shop"})
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	if c := <-codes; c.Work != "w_1" || c.Code != "15550199" || c.App != "com.example.shop" || c.Line != tr.Line {
		t.Fatalf("%+v", c)
	}
	c := e.only(t, wire.Ringing)
	if c.Wait != w.ID || c.Number != "" || c.Name != "" {
		t.Fatalf("the number shows in the state: %+v", c)
	}
	unanswered(t, o)
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	got := e.waitStatus(t, "missed")
	if got.Wait != w.ID {
		t.Fatalf("%+v", got)
	}
	select {
	case n := <-e.notices:
		t.Fatalf("a notice for an awaited call: %+v", n)
	default:
	}
	l := e.svc.Waits()
	if len(l.Items) != 1 || len(l.Items[0].Calls) != 1 || l.Items[0].Calls[0].Number != "+15550199" || l.Items[0].Calls[0].Answered {
		t.Fatalf("%+v", l)
	}
	none(t, codes)
}

func TestAWaitForAVoiceIsAnsweredAndHeard(t *testing.T) {
	t.Parallel()
	e, tr, _, codes := waiting(t, WaitInput{Mode: "voice"}, ForTask{Work: "w_1"})
	o := newOffer(tr.ID, voice.Party{Anonymous: true}, "x")
	e.set.set(KeyBlockSpam, "true")
	e.phone.in <- o
	far := <-o.answered
	c := e.only(t, wire.Active)
	if c.By == nil || c.By.Kind != wire.ByWait {
		t.Fatalf("%+v", c)
	}
	h := e.svc.hand(t)
	h.sounds(t, wire.Listen{Req: 1, Call: c.ID, SDP: offer})
	h.sounds(t, wire.Take{Req: 2, Call: c.ID, SDP: offer})
	if c = e.only(t, wire.Active); c.By.Kind != wire.ByDevice {
		t.Fatalf("%+v", c)
	}
	_ = far.Hangup(t.Context())
	e.waitStatus(t, "completed")
	none(t, codes)
	if l := e.svc.Waits(); !l.Items[0].Calls[0].Answered || l.Items[0].Calls[0].Number != "" {
		t.Fatalf("%+v", l)
	}
}

func TestAnUnheardAwaitedCallEnds(t *testing.T) {
	t.Parallel()
	e, tr, _, _ := waiting(t, WaitInput{Mode: "voice"}, ForTask{})
	e.svc.waitCall = 50 * time.Millisecond
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	<-o.answered
	if c := e.waitStatus(t, "completed"); c.Reason != string(wire.EndLimit) {
		t.Fatalf("%+v", c)
	}
}

func TestAWaitThatDoesNotKnowRingsFirst(t *testing.T) {
	t.Parallel()
	e, tr, _, codes := waiting(t, WaitInput{Mode: "unknown"}, ForTask{Work: "w_1"})
	e.svc.waitRing = 150 * time.Millisecond
	gone := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- gone
	<-gone.rang
	gone.cancel()
	if c := e.waitStatus(t, "missed"); c.Reason != string(wire.EndCancelled) {
		t.Fatalf("%+v", c)
	}
	waitFor(t, "the call to go", func() bool { return len(e.svc.calls()) == 0 })
	none(t, codes)
	if l := e.svc.Waits(); l.Items[0].Given != 0 || len(l.Items[0].Calls) != 1 || l.Items[0].Calls[0].Number != "+15550199" {
		t.Fatalf("a stranger who hung up brought the code: %+v", l)
	}
	e.clock.Add(1)
	stays := newOffer(tr.ID, caller("+15550198"), "x")
	e.phone.in <- stays
	<-stays.rang
	far := <-stays.answered
	_ = far.Hangup(t.Context())
	e.waitStatus(t, "completed")
	none(t, codes)
}

func TestANumberThatRangOutIsNoCode(t *testing.T) {
	t.Parallel()
	e, tr, _, codes := waiting(t, WaitInput{Mode: "unknown"}, ForTask{Work: "w_1"})
	if _, err := e.svc.st.DB.ExecContext(t.Context(), `INSERT INTO tel_calls (id, line_id, peer, direction, status, at, wait_answered)
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) SELECT 'tc_old' || i, ?, '', 'in', 'missed', ?, 1 FROM n`, wire.WaitCallsPerDay, tr.Line, e.svc.now().Unix()); err != nil {
		t.Fatal(err)
	}
	e.clock.Add(1)
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	unanswered(t, o)
	if c := e.waitStatus(t, "missed"); c.Reason != string(wire.EndUnanswered) {
		t.Fatalf("%+v", c)
	}
	none(t, codes)
}

func TestCallsThatAreNotForTheWait(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		in   WaitInput
		from voice.Party
		spam string
	}{
		{"a contact", WaitInput{Mode: "voice"}, caller("+15550142"), "false"},
		{"another number", WaitInput{Mode: "voice", From: "+15550111"}, caller("+15550199"), "false"},
		{"a hidden number while one is named", WaitInput{Mode: "voice", From: "+15550111"}, voice.Party{Anonymous: true}, "true"},
		{"a forged number", WaitInput{Mode: "voice"}, voice.Party{Number: "+15550199", Verified: voice.Failed}, "true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e, tr, _, codes := waiting(t, c.in, ForTask{Work: "w_1"})
			e.silent(t, tr.Line)
			e.set.set(KeyBlockSpam, c.spam)
			o := newOffer(tr.ID, c.from, "x")
			e.phone.in <- o
			waitFor(t, "reject", func() bool { return o.rejection() != 0 })
			select {
			case <-o.answered:
				t.Fatal("answered")
			default:
			}
			none(t, codes)
			if l := e.svc.Waits(); len(l.Items[0].Calls) != 0 {
				t.Fatalf("%+v", l)
			}
		})
	}
}

func TestACallThatFitsTwoWaitsIsNobodys(t *testing.T) {
	t.Parallel()
	e, tr, _, codes := waiting(t, WaitInput{Mode: "number"}, ForTask{Work: "w_1"})
	if _, err := e.svc.OpenWait(t.Context(), WaitInput{Line: tr.Line, Mode: "number"}, ForTask{Work: "w_2"}); err != nil {
		t.Fatal(err)
	}
	e.silent(t, tr.Line)
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	none(t, codes)
}

func TestWaitsHaveLimits(t *testing.T) {
	t.Parallel()
	e, tr, w, codes := waiting(t, WaitInput{Mode: "voice"}, ForTask{Work: "w_1"})
	ctx := t.Context()
	if again, err := e.svc.OpenWait(ctx, WaitInput{Line: tr.Line, Mode: "voice"}, ForTask{Work: "w_1"}); err != nil || again.ID != w.ID {
		t.Fatalf("%+v %v", again, err)
	}
	for _, bad := range []WaitInput{{Line: tr.Line, Mode: "loud"}, {Line: tr.Line, Mode: "voice", From: "abc"}} {
		if _, err := e.svc.OpenWait(ctx, bad, ForTask{}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := e.svc.OpenWait(ctx, WaitInput{Line: "tl_none", Mode: "voice"}, ForTask{}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	for _, code := range []string{"12", "1234567890123", "12.34", "\u0661\u0662\u0663", ""} {
		if err := e.svc.GiveCode(ctx, w.ID, "", code); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", code, err)
		}
	}
	if err := e.svc.GiveCode(ctx, w.ID, "", "48 29-13"); err != nil {
		t.Fatal(err)
	}
	if c := <-codes; c.Code != "482913" || c.Work != "w_1" {
		t.Fatalf("%+v", c)
	}
	mine, err := e.svc.OpenWait(ctx, WaitInput{Line: tr.Line, Mode: "voice"}, ForTask{})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.GiveCode(ctx, mine.ID, "", "482913"); !errors.Is(err, ErrNotFound) {
		t.Fatal("a code was given to a wait without a task", err)
	}
	for i := len(e.svc.Waits().Items); i < wire.MaxWaits; i++ {
		if _, err := e.svc.OpenWait(ctx, WaitInput{Line: tr.Line, Mode: "voice", From: fmt.Sprintf("+155501%02d", i)}, ForTask{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.OpenWait(ctx, WaitInput{Line: tr.Line, Mode: "unknown"}, ForTask{}); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if err := e.svc.CloseWait(w.ID); err != nil || !errors.Is(e.svc.CloseWait(w.ID), ErrNotFound) {
		t.Fatal(err)
	}
	e.clock.Add(int64(wire.MaxWait/time.Second) + 1)
	if l := e.svc.Waits(); len(l.Items) != 0 {
		t.Fatalf("%+v", l)
	}
	if err := e.svc.GiveCode(ctx, mine.ID, "", "482913"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOnlyTenCallsADayAreAnsweredForWaits(t *testing.T) {
	t.Parallel()
	e, tr, _, _ := waiting(t, WaitInput{Mode: "voice"}, ForTask{})
	for range wire.WaitCallsPerDay {
		o := newOffer(tr.ID, caller("+15550199"), "x")
		e.phone.in <- o
		far := <-o.answered
		_ = far.Hangup(t.Context())
		waitFor(t, "the call to end", func() bool { return len(e.svc.calls()) == 0 })
	}
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	unanswered(t, o)
}

func TestAgentsDoNotSeeAwaitedCalls(t *testing.T) {
	t.Parallel()
	e, tr, _, _ := waiting(t, WaitInput{Mode: "number"}, ForTask{Work: "w_1"})
	e.svc.agentsMay = func(context.Context) bool { return true }
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	id := e.waitStatus(t, "missed").ID
	if err := e.svc.st.Q.TranscriptAsk(t.Context(), db.TranscriptAskParams{CallID: id, At: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.TranscriptFor(t.Context(), true, id); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []bool{false, true} {
		for _, query := range []string{"", "0199"} {
			if l, err := e.svc.AgentCalls(t.Context(), owner, query, 0); err != nil || len(l) != 0 {
				t.Fatalf("%v %q: %+v %v", owner, query, l, err)
			}
		}
		if _, err := e.svc.AgentTranscript(t.Context(), owner, id, 0); !errors.Is(err, ErrNotFound) {
			t.Fatal(owner, err)
		}
	}
	if l, err := e.svc.List(t.Context(), ListInput{Query: "0199", Waited: true}); err != nil || len(l.Items) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := e.svc.TranscriptFor(t.Context(), false, id); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestWaitsAreForTheOwnersSession(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	body := `{"line":"` + tr.Line + `","mode":"voice"}`
	status, got := e.a.Do(http.MethodPost, "/api/v1/calls/waits", body)
	var w CallWait
	if status != 200 || json.Unmarshal([]byte(got), &w) != nil || w.For != "owner" {
		t.Fatalf("%d %s", status, got)
	}
	if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/waits", strings.Replace(body, "voice", "loud", 1)); status != 422 {
		t.Fatal(status)
	}
	path := "/api/v1/calls/waits/" + w.ID
	_, tok, err := e.a.Auth.CreateAPIToken(t.Context(), "agent", []string{"numbers.read", "numbers.write"})
	if err != nil {
		t.Fatal(err)
	}
	e.a.Token = tok
	for _, r := range [][3]string{
		{http.MethodGet, "/api/v1/calls/waits", ""},
		{http.MethodPost, "/api/v1/calls/waits", body},
		{http.MethodDelete, path, ""},
		{http.MethodPost, path + "/code", `{"code":"1234"}`},
	} {
		if status, _ := e.a.Do(r[0], r[1], r[2]); status != 403 {
			t.Errorf("%s %s: %d", r[0], r[1], status)
		}
	}
	if l := e.svc.Waits(); len(l.Items) != 1 {
		t.Fatalf("%+v", l)
	}
}

func TestATaskThatEndsTakesItsWaitsWithIt(t *testing.T) {
	t.Parallel()
	e, tr, _, _ := waiting(t, WaitInput{Mode: "voice"}, ForTask{Work: "w_1"})
	for _, who := range []ForTask{{Work: "w_2"}, {}} {
		if _, err := e.svc.OpenWait(t.Context(), WaitInput{Line: tr.Line, Mode: "voice"}, who); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.EndTaskWaits(func(wk string) bool { return wk == "w_2" })
	l := e.svc.Waits().Items
	if len(l) != 2 || l[0].task != "w_2" || l[1].For != "owner" {
		t.Fatalf("%+v", l)
	}
}

func TestATaskHearsThatTheOwnerStoppedItsLastWait(t *testing.T) {
	t.Parallel()
	e := setup(t)
	var got []WaitStop
	e.svc.waitStopped = func(w WaitStop) { got = append(got, w) }
	line := e.trunk(t, SipTrunkInput{}).Line
	open := func(mode string, who ForTask) string {
		t.Helper()
		w, err := e.svc.OpenWait(t.Context(), WaitInput{Line: line, Mode: mode}, who)
		if err != nil {
			t.Fatal(err)
		}
		return w.ID
	}
	stop := func(id string) {
		t.Helper()
		if err := e.svc.StopWait(id); err != nil {
			t.Fatal(err)
		}
	}
	task := ForTask{Work: "w_1"}
	stop(open("number", ForTask{}))
	first, second := open("number", task), open("voice", task)
	stop(first)
	if len(got) != 2 || !got[0].Open || !got[1].Open {
		t.Fatalf("%+v", got)
	}
	stop(second)
	if len(got) != 3 || got[2] != (WaitStop{Work: "w_1"}) {
		t.Fatalf("%+v", got)
	}
	third := open("voice", task)
	if err := e.svc.GiveCode(t.Context(), third, "", "4829"); err != nil {
		t.Fatal(err)
	}
	stop(third)
	if len(got) != 5 || got[4] != (WaitStop{Work: "w_1", Settled: true}) {
		t.Fatalf("%+v", got)
	}
	e.svc.EndTaskWaits(func(string) bool { return false })
	_ = open("voice", task)
	e.svc.EndTaskWaits(func(string) bool { return false })
	if len(got) != 6 {
		t.Fatalf("a task that is over was told: %+v", got)
	}
	fourth := open("voice", task)
	e.svc.runOut(fourth)
	stop(fourth)
	if len(got) != 8 || got[7] != (WaitStop{Work: "w_1", Settled: true}) {
		t.Fatalf("a wait that ran out was taken off the list: %+v", got)
	}
}
