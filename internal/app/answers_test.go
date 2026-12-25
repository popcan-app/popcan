package app

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/runs"
)

func TestAChangedAnswerSettlesWhatWaits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	_, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	event, err := e.a.Surfaces.Calendar.Create(ctx, calendar.CalendarInput{Title: "Dentist", Start: 1_799_575_200, End: 1_799_578_800})
	if err != nil {
		t.Fatal(err)
	}
	e.asksFirst()
	path := "/api/v1/calendar/" + event.ID
	if c, b := e.do(token, http.MethodDelete, path, ""); c != http.StatusForbidden || len(e.waiting()) != 1 {
		t.Fatal(c, b)
	}
	e.set("agents.delete", "yes")
	if len(e.waiting()) != 0 {
		t.Fatal("the question is still open")
	}
	if c, b := e.do(token, http.MethodDelete, path, ""); c >= 300 {
		t.Fatal(c, b)
	}

	first := e.run(ctx, "text", map[string]any{"texts": []string{"a"}}, "")
	if first.Status != runs.StatusWaiting {
		t.Fatalf("%+v", first)
	}
	e.set("agents.send", "limit")
	if r := e.settled(first.ID); r.Status != runs.StatusDone || len(e.sms.all()) != 1 {
		t.Fatalf("%+v %v", r, e.sms.all())
	}

	e.set("agents.send", "ask")
	second := e.run(ctx, "text", map[string]any{"texts": []string{"b"}}, "")
	if c, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"+15550142","text":"x"}`); c >= 300 || len(e.waiting()) != 2 {
		t.Fatal(c, b, len(e.waiting()))
	}
	e.set("agents.send", "never")
	if r := e.settled(second.ID); r.Status != runs.StatusFailed || len(e.sms.all()) != 1 || len(e.waiting()) != 0 {
		t.Fatalf("%+v %v %d", r, e.sms.all(), len(e.waiting()))
	}
}
