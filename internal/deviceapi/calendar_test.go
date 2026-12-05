package deviceapi_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestCalendarAgainstFake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	srv.Handle("calendar.calendars", func(*deviceapitest.Call) (any, error) {
		return json.RawMessage(`{"calendars":[{"localId":3,"name":"Work","color":"#112233","visible":true},{"localId":3,"name":"dup"},{"localId":"bad id","name":"x"}]}`), nil
	})
	srv.Handle("calendar.list", func(c *deviceapitest.Call) (any, error) {
		var p struct{ Offset, Limit int }
		_ = json.Unmarshal(c.Params, &p)
		if p.Offset > 0 {
			return json.RawMessage(`{"events":[],"total":2}`), nil
		}
		return json.RawMessage(`{"events":[{"localId":7,"event":{"localCalendarId":3,"title":"Stand-up","start":1765263600000,"end":1765264500000,"status":"weird"}},{"localId":8},{"localId":7,"event":{"title":"dup"}}],"total":2}`), nil
	})
	var launched map[string]any
	srv.Handle("display.launch", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &launched)
		return map[string]any{"component": "com.android.calendar/.EventInfoActivity", "chooser": false}, nil
	})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	cals, err := c.CalendarCalendars(ctx)
	if err != nil || len(cals) != 1 || cals[0].Name != "Work" {
		t.Fatalf("%+v %v", cals, err)
	}
	list, err := c.CalendarList(ctx, 0, 100)
	if err != nil || len(list.Events) != 1 || list.Events[0].LocalID != "7" || list.Events[0].Event.Status != "" || list.Events[0].Event.LocalCalendarID != "3" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := c.CalendarList(ctx, 0, deviceapi.MaxCalendarBatch+1); err == nil {
		t.Fatal("over the batch cap")
	}
	comp, err := c.OpenCalendarEvent(ctx, 0, "7")
	if err != nil || comp == "" || launched["uri"] != "content://com.android.calendar/events/7" {
		t.Fatalf("%v %v %v", comp, err, launched)
	}
	for _, bad := range []deviceapi.Ref{"", "s:abc", "7/../1", "-1", deviceapi.Ref(strings.Repeat("9", 30))} {
		if _, err := c.OpenCalendarEvent(ctx, 0, bad); err == nil {
			t.Fatalf("opened %q", bad)
		}
	}
	if _, err := c.OpenCalendarEvent(ctx, -1, "7"); err == nil {
		t.Fatal("negative display")
	}
}

func TestDecodeCalendarHostile(t *testing.T) {
	long := strings.Repeat("x", 100000)
	raw, _ := json.Marshal(map[string]any{"events": []any{map[string]any{"localId": 1, "event": map[string]any{"title": long + "\u202e", "description": long, "rrule": long, "reminders": make([]int, 500)}}}, "total": -5})
	out, err := deviceapi.DecodeCalendarList(raw, 10)
	if err != nil || len(out.Events) != 1 || out.Total != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	e := out.Events[0].Event
	if len(e.Title) > 1024 || len(e.Description) > deviceapi.MaxContactString || len(e.RRule) > 300 || len(e.Reminders) > 50 {
		t.Fatal("caps")
	}
	if _, err := deviceapi.DecodeCalendarList([]byte(`{"events":`), 10); err == nil {
		t.Fatal("truncated")
	}
	if _, err := deviceapi.DecodeCalendarCalendars([]byte(`[]`)); err == nil {
		t.Fatal("wrong shape")
	}
}

func FuzzDecodeCalendarList(f *testing.F) {
	f.Add([]byte(`{"events":[{"localId":1,"id":"e1","event":{"title":"A","start":1,"end":2,"rrule":"FREQ=DAILY","duration":"PT1H"}}],"total":1}`))
	f.Add([]byte(`{"events":[{"localId":"s","event":null}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeCalendarList(raw, 20)
		if err != nil {
			return
		}
		if len(out.Events) > 20 || out.Total < 0 {
			t.Fatal("caps")
		}
		for _, e := range out.Events {
			if !deviceapi.ValidRef(e.LocalID) || e.Event == nil {
				t.Fatal("ref")
			}
			if len(e.Event.Title) > 1024 || !utf8.ValidString(e.Event.Title) || len(e.Event.Reminders) > 50 {
				t.Fatal("event caps")
			}
		}
	})
}

func FuzzDecodeCalendarCalendars(f *testing.F) {
	f.Add([]byte(`{"calendars":[{"localId":1,"id":"work","name":"Work","color":"#000000","visible":true,"readOnly":false}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeCalendarCalendars(raw)
		if err != nil {
			return
		}
		if len(out) > deviceapi.MaxCalendars {
			t.Fatal("cap")
		}
		for _, c := range out {
			if !deviceapi.ValidRef(c.LocalID) || len(c.Name) > 1024 {
				t.Fatal("calendar")
			}
		}
	})
}
