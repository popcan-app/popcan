package calls

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/voice"
)

func (e *env) waits(t *testing.T) []CallWait {
	t.Helper()
	l, err := e.svc.WaitList(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return l.Items
}

var trainTask = ForTask{Work: "w_1", Chat: "chat_1", Title: "Find a train"}

func TestAWaitThatRanOutIsListedForAnHour(t *testing.T) {
	t.Parallel()
	e, _, w, codes := waiting(t, WaitInput{Mode: "voice", From: "+15550111"}, trainTask)
	if l := e.waits(t); len(l) != 1 || l[0].State != "open" || l[0].Task == nil || l[0].Task.Title != "Find a train" || l[0].Task.Chat != "chat_1" || l[0].Opened == 0 {
		t.Fatalf("%+v", l)
	}
	e.clock.Add(int64(wire.MaxWait/time.Second) + 1)
	if l := e.waits(t); len(l) != 1 || l[0].State != "over" || l[0].ID != w.ID {
		t.Fatalf("%+v", l)
	}
	if st := e.svc.stateFor("x"); len(st.Waits) != 0 || len(e.svc.Waits().Items) != 0 {
		t.Fatalf("devices still see it: %+v", st)
	}
	again, err := e.svc.WaitAgain(t.Context(), w.ID)
	if err != nil || again.ID == w.ID || again.From != "+15550111" || again.Mode != "voice" || again.task != "w_1" || again.Task == nil {
		t.Fatalf("%+v %v", again, err)
	}
	if l := e.waits(t); len(l) != 1 || l[0].State != "open" {
		t.Fatalf("%+v", l)
	}
	e.clock.Add(int64(wire.MaxWait/time.Second) + 1)
	e.waits(t)
	e.svc.EndTaskWaits(func(string) bool { return false })
	if _, err := e.svc.WaitAgain(t.Context(), again.ID); !errors.Is(err, ErrTaskOver) {
		t.Fatal(err)
	}
	if err := e.svc.GiveCode(t.Context(), again.ID, "", "482913"); !errors.Is(err, ErrTaskOver) {
		t.Fatal(err)
	}
	none(t, codes)
	if l := e.waits(t); len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	e.clock.Add(int64(ranOutKeep/time.Second) + 1)
	if l := e.waits(t); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	if _, err := e.svc.WaitAgain(t.Context(), again.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestStoppingAWaitHangsUpItsCall(t *testing.T) {
	t.Parallel()
	for _, taken := range []bool{false, true} {
		e, tr, w, _ := waiting(t, WaitInput{Mode: "voice"}, trainTask)
		o := newOffer(tr.ID, caller("+15550199"), "x")
		e.phone.in <- o
		far := <-o.answered
		c := e.only(t, wire.Active)
		if taken {
			e.svc.hand(t).sounds(t, wire.Take{Req: 1, Call: c.ID, SDP: offer})
		}
		if err := e.svc.StopWait(w.ID); err != nil {
			t.Fatal(err)
		}
		if !taken {
			e.waitStatus(t, "completed")
			continue
		}
		if c := e.only(t, wire.Active); c.By.Kind != wire.ByDevice {
			t.Fatalf("%+v", c)
		}
		_ = far.Hangup(t.Context())
	}
}

func TestStoppingAWaitEndsWhatRingsForIt(t *testing.T) {
	t.Parallel()
	e, tr, w, _ := waiting(t, WaitInput{Mode: "unknown"}, trainTask)
	e.steady()
	e.svc.waitRing = 5 * time.Second
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	e.only(t, wire.Ringing)
	waitFor(t, "the time it is answered", func() bool {
		l := e.waits(t)
		return len(l[0].Calls) == 1 && l[0].Calls[0].State == "ringing" && l[0].Calls[0].AnswersAt == e.clock.Load()*1000+5000
	})
	if err := e.svc.StopWait(w.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	unanswered(t, o)
}

func TestACallKnowsTheTaskItsCodeWentTo(t *testing.T) {
	t.Parallel()
	e, tr, w, codes := waiting(t, WaitInput{Mode: "voice"}, trainTask)
	ids := []string{}
	for _, from := range []string{"+15550198", "+15550199"} {
		o := newOffer(tr.ID, caller(from), "x")
		e.phone.in <- o
		far := <-o.answered
		ids = append(ids, e.only(t, wire.Active).ID)
		_ = far.Hangup(t.Context())
		waitFor(t, "end", func() bool { return e.svc.find(ids[len(ids)-1]) == nil })
	}
	if err := e.svc.GiveCode(t.Context(), w.ID, "tc_other", "482913"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	none(t, codes)
	if err := e.svc.GiveCode(t.Context(), w.ID, ids[0], "482913"); err != nil {
		t.Fatal(err)
	}
	<-codes
	if l := e.waits(t); l[0].Given == 0 || !l[0].Calls[0].Given || l[0].Calls[1].Given || l[0].Calls[1].State != "ended" {
		t.Fatalf("%+v", l)
	}
	l, err := e.svc.Conversations(t.Context(), ConversationsInput{Filter: "task"})
	if err != nil || len(l.Items) != 1 || l.Items[0].Event.ID != ids[0] || l.Items[0].Event.Call.Task.Chat != "chat_1" || !l.Items[0].Event.Call.Waited {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestAWaitOpensAgainOverTheAPI(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	w, err := e.svc.OpenWait(t.Context(), WaitInput{Line: tr.Line, Mode: "voice"}, ForTask{})
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string, want int) {
		t.Helper()
		if status, got := e.a.Do(http.MethodPost, "/api/v1/calls/waits", body); status != want {
			t.Fatalf("%s: %d %s", body, status, got)
		}
	}
	post(`{"again":"`+w.ID+`"}`, 404)
	post(`{}`, 404)
	post(`{"line":"`+tr.Line+`"}`, 422)
	e.clock.Add(int64(wire.MaxWait/time.Second) + 1)
	post(`{"again":"`+w.ID+`"}`, 200)
	if status, body := e.a.Do(http.MethodGet, "/api/v1/calls/waits", ""); status != 200 || strings.Contains(body, w.ID) {
		t.Fatal(status, body)
	}
}

func TestEachSideOfARecordingHasItsLoudness(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{})
	e.svc.logCall(t.Context(), "tc_two", tr.Line, "+15550142", "in", "completed", "panel", "")
	r := e.svc.newRecorder("tc_two", "recording", MaxRecording, true)
	loud, still := audio.Tone(300, voice.FrameSamples, 0.8, 0), make([]int16, voice.FrameSamples)
	for i := range 200 {
		if i < 100 {
			r.add(0, loud)
			r.add(1, still)
		} else {
			r.add(0, still)
			r.add(1, loud)
		}
	}
	e.svc.saveMedia(t.Context(), "tc_two", r)
	d, err := e.svc.Conversation(t.Context(), ConversationInput{ID: "tc_two"})
	if err != nil {
		t.Fatal(err)
	}
	m := d.Events[0].Call.Media
	if len(m.Them) != len(m.Peaks) || len(m.You) != len(m.Peaks) || m.Them[1] < 0.5 || m.You[1] > 0.1 || slices.Max(m.Them[len(m.Them)*3/4:]) > 0.1 || m.You[len(m.You)-2] < 0.5 {
		t.Fatalf("%+v", m)
	}
}

func TestTheLastSoundCheckIsKept(t *testing.T) {
	t.Parallel()
	e := setup(t)
	sound := func() *SoundResult {
		o, err := e.svc.CallsOverview(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return o.Sound
	}
	if sound() != nil {
		t.Fatal("a result before a check")
	}
	for _, works := range []bool{true, false} {
		e.soft.slow = !works
		e.svc.soundWait = 50 * time.Millisecond
		if _, err := e.svc.CheckSound(t.Context(), "192.0.2.4", "v=0"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the result", func() bool { s := sound(); return s != nil && s.Works == works })
	}
	e.set.set(KeySoundPort, "20002")
	if sound() != nil {
		t.Fatal("the result of another port")
	}
}

func TestTheNoticeSaysWhatIsPlayed(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyNoticeLanguage, "de")
	if n := e.svc.Notice(t.Context()); n.Language != "de" || n.Kind != "recorded" || n.Start != "after" || n.ChangedAt != 0 {
		t.Fatalf("%+v", n)
	}
	e.set.set(KeyRecordStart, StartOnce)
	e.set.set(KeyTranscribe, "any")
	n, err := e.svc.SetNotice(t.Context(), CallNoticeInput{Scope: NoticeOff, Version: NoticeVersion, Accepted: true})
	if err != nil || n.Kind != "transcribed" || n.Start != "once" || n.ChangedAt != e.clock.Load() {
		t.Fatalf("%+v %v", n, err)
	}
}

func TestAWaitDoesNotOpenAgainWhileItsCallGoesOn(t *testing.T) {
	t.Parallel()
	e, tr, w, codes := waiting(t, WaitInput{Mode: "voice"}, trainTask)
	o := newOffer(tr.ID, caller("+15550199"), "x")
	e.phone.in <- o
	far := <-o.answered
	call := e.only(t, wire.Active).ID
	e.svc.runOut(w.ID)
	if _, err := e.svc.WaitAgain(t.Context(), w.ID); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if err := e.svc.GiveCode(t.Context(), w.ID, call, "482913"); err != nil {
		t.Fatal(err)
	}
	<-codes
	_ = far.Hangup(t.Context())
	waitFor(t, "end", func() bool { return e.svc.find(call) == nil })
	if _, err := e.svc.WaitAgain(t.Context(), w.ID); err != nil {
		t.Fatal(err)
	}
}
