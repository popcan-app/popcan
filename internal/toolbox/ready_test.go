package toolbox_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func fixed(v string) map[string]json.RawMessage {
	return map[string]json.RawMessage{"calendar": json.RawMessage(v)}
}

func TestAFixedCalendarIsTheOnlyOne(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cal := calendar.New(st, time.Now, time.LoadLocation)
	box, err := toolbox.Default(toolbox.Deps{Calendar: cal, Zone: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Hour).Unix()
	ids := map[string]string{}
	for _, name := range []string{"Work", "Private"} {
		it, err := cal.Create(t.Context(), calendar.CalendarInput{Calendar: name, Title: name + " event", Start: at, End: at + 60})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = it.EventID
	}
	c := toolbox.Caller{Kind: "service", ID: "svk_a", Fixed: fixed(`"Work"`)}
	res, err := box.CallReady(t.Context(), c, "calendar_list", json.RawMessage(`{"calendar":"Work"}`))
	if err != nil || !strings.Contains(res.Text, "Work event") || strings.Contains(res.Text, "Private") {
		t.Fatal(res.Text, err)
	}
	if _, err := box.CallReady(t.Context(), c, "calendar_save", json.RawMessage(`{"calendar":"Work","id":"`+ids["Private"]+`","title":"Taken"}`)); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatal(err)
	}
	if it, _ := cal.Get(t.Context(), ids["Private"]); it.Title != "Private event" || it.Calendar != "Private" {
		t.Fatalf("%+v", it)
	}
	if _, err := box.CallReady(t.Context(), c, "calendar_save", json.RawMessage(`{"calendar":"Work","id":"`+ids["Work"]+`","title":"Moved"}`)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"calendar_delete", "runs_wait", "nothing", ""} {
		if _, err := box.CallReady(t.Context(), c, name, json.RawMessage(`{}`)); !errors.Is(err, toolbox.ErrUnknownTool) {
			t.Errorf("%s: %v", name, err)
		}
	}
	in, err := box.ReadyInput("calendar_save", fixed(`"Work"`))
	if err != nil || strings.Contains(string(in), `"calendar"`) || !strings.Contains(string(in), `"title"`) {
		t.Fatal(string(in), err)
	}
	for _, bad := range []map[string]json.RawMessage{fixed(`7`), fixed(`""`), fixed(`" "`), fixed(`{`), {"title": json.RawMessage(`"x"`)}, {"nope": json.RawMessage(`1`)}} {
		if _, err := box.ReadyInput("calendar_save", bad); err == nil {
			t.Errorf("fixed %s", bad)
		}
	}
	if l := box.Ready(); len(l) != 2 || l[0].Name != "calendar_list" {
		t.Fatalf("%+v", l)
	}
}

func TestAnAgentChangesOneTimeOfASeries(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC)
	cal := calendar.New(st, func() time.Time { return now }, time.LoadLocation)
	box, err := toolbox.Default(toolbox.Deps{Calendar: cal, Zone: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cal.Import(t.Context(), []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:choir\r\nDTSTART:20270104T190000Z\r\nDTEND:20270104T200000Z\r\nRRULE:FREQ=WEEKLY;COUNT=3\r\nSUMMARY:Choir\r\nX-ROOM:7\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"), ""); err != nil {
		t.Fatal(err)
	}
	c := toolbox.Caller{Kind: "owner", Lite: true, Can: func(string) bool { return true }}
	call := func(name, args string) string {
		t.Helper()
		r, err := box.Call(t.Context(), c, name, json.RawMessage(args))
		if err != nil {
			t.Fatal(name, err)
		}
		return r.Text
	}
	titles := func() (out []string, ids []string) {
		r, err := cal.Range(t.Context(), now.Unix(), now.AddDate(0, 0, 60).Unix())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range r.Events {
			out, ids = append(out, e.Title), append(ids, e.ID)
		}
		return out, ids
	}
	_, ids := titles()
	if len(ids) != 3 {
		t.Fatal(ids)
	}
	if text := call("calendar_list", `{"from":"2027-01-04","days":30}`); !strings.Contains(text, `"oneId":"`+ids[1]+`"`) {
		t.Fatal(text)
	}
	call("calendar_save", `{"id":"`+ids[1]+`","title":"Concert"}`)
	if got, _ := titles(); strings.Join(got, ",") != "Choir,Concert,Choir" {
		t.Error(got)
	}
	call("calendar_delete", `{"id":"`+ids[2]+`"}`)
	event, _, _ := strings.Cut(ids[0], "@")
	call("calendar_save", `{"id":"`+event+`","note":"Bring water"}`)
	if got, _ := titles(); strings.Join(got, ",") != "Choir,Concert" {
		t.Error(got)
	}
	if raw, _, err := cal.Object(t.Context(), event); err != nil || strings.Count(string(raw), "X-ROOM:7") != 2 {
		t.Errorf("%s %v", raw, err)
	}
}

func TestAFixedArgumentLeavesTheInput(t *testing.T) {
	t.Parallel()
	schema := json.RawMessage(`{"type":"object","properties":{"a":{"type":"integer","minimum":1},"b":{"type":"string"},"id":{"type":"string"}},"required":["a","b"],"additionalProperties":false}`)
	got, err := toolbox.FixInput(schema, map[string]json.RawMessage{"a": json.RawMessage(`2`)}, []string{"id"})
	if err != nil || string(got) != `{"additionalProperties":false,"properties":{"b":{"type":"string"}},"required":["b"],"type":"object"}` {
		t.Fatal(string(got), err)
	}
	if got, err = toolbox.FixInput(schema, nil, []string{"id"}); err != nil || string(got) != string(schema) {
		t.Fatal(string(got), err)
	}
	if _, err := toolbox.FixInput(schema, map[string]json.RawMessage{"a": json.RawMessage(`0`)}, nil); err == nil {
		t.Fatal("a value the tool refuses was fixed")
	}
}
