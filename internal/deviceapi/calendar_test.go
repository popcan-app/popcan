package deviceapi_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestCalendarAgainstFake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	srv.Handle("calendar.accounts", func(*deviceapitest.Call) (any, error) {
		return json.RawMessage(`{"calendars":[{"localId":3,"account":"ada@example.com","accountType":"com.example","name":"Work","color":"#112233","synced":true}],"truncated":false}`), nil
	})
	var asked map[string]int64
	srv.Handle("calendar.events", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &asked)
		return json.RawMessage(`{"events":[{"localId":7,"event":{"localCalendarId":3,"title":"Stand-up","start":1765263600000,"end":1765264500000,"status":"weird"}}],"more":true}`), nil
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
	all, err := c.CalendarAccounts(ctx)
	if err != nil || len(all.Calendars) != 1 || all.Calendars[0].Account != "ada@example.com" || !all.Calendars[0].Synced {
		t.Fatalf("%+v %v", all, err)
	}
	list, err := c.CalendarEvents(ctx, 3, 5, 100)
	if err != nil || len(list.Events) != 1 || !list.More || list.Events[0].LocalID != 7 || list.Events[0].Event.Status != "" || asked["calendar"] != 3 || asked["after"] != 5 || asked["limit"] != 100 {
		t.Fatalf("%+v %v %v", list, err, asked)
	}
	if _, err := c.CalendarEvents(ctx, 3, 0, deviceapi.MaxCalendarBatch+1); err == nil {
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

func TestACalendarAnswerIsReadInFullOrRefused(t *testing.T) {
	t.Parallel()
	const good = `{"localId":%d,"event":{"localCalendarId":3,"title":"A","start":1,"end":2}}`
	event := func(id int) string { return strings.Replace(good, "%d", strconv.Itoa(id), 1) }
	for name, raw := range map[string]string{
		"cut off":               `{"events":[`,
		"no list":               `{"more":false}`,
		"another calendar":      `{"events":[{"localId":9,"event":{"localCalendarId":4,"start":1}}]}`,
		"no event":              `{"events":[{"localId":9}]}`,
		"a page that is behind": `{"events":[` + event(5) + `]}`,
		"twice the same":        `{"events":[` + event(9) + `,` + event(9) + `]}`,
		"more than asked for":   `{"events":[` + event(6) + `,` + event(7) + `,` + event(8) + `]}`,
		"more after nothing":    `{"events":[],"more":true}`,
		"an id in words":        `{"events":[{"localId":"x","event":{"localCalendarId":3}}]}`,
	} {
		if out, err := deviceapi.DecodeCalendarEvents([]byte(raw), 3, 5, 2); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Errorf("%s: %+v %v", name, out, err)
		}
	}
	if out, err := deviceapi.DecodeCalendarEvents([]byte(`{"events":[`+event(6)+`,`+event(9)+`]}`), 3, 5, 2); err != nil || len(out.Events) != 2 {
		t.Errorf("%+v %v", out, err)
	}
	many := strings.Repeat(`{"localId":1},`, deviceapi.MaxCalendars)
	for name, raw := range map[string]string{
		"no list": `{}`, "wrong shape": `[]`, "twice the same": `{"calendars":[{"localId":1},{"localId":1}]}`, "a negative id": `{"calendars":[{"localId":-1}]}`,
		"too many": `{"calendars":[` + many + `{"localId":2}]}`,
	} {
		if out, err := deviceapi.DecodeCalendarAccounts([]byte(raw)); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Errorf("%s: %+v %v", name, out, err)
		}
	}
}

func TestLongTextsOfACalendarAreCutAndLongRulesAreNot(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 100000)
	rule := "FREQ=DAILY;" + strings.Repeat("INTERVAL=1;", 40) + "COUNT=2"
	raw, _ := json.Marshal(map[string]any{"events": []any{map[string]any{"localId": 1, "event": map[string]any{"localCalendarId": 3, "title": long + "\u202e", "description": long, "rrule": rule, "rdate": long}}}})
	out, err := deviceapi.DecodeCalendarEvents(raw, 3, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if e := out.Events[0].Event; len(e.Title) > 1024 || len(e.Description) > 16<<10 || e.RRule != deviceapi.TooLong || e.RDate != deviceapi.TooLong {
		t.Fatalf("%d %d %.40s %.40s", len(e.Title), len(e.Description), e.RRule, e.RDate)
	}
}

func FuzzDecodeCalendarEvents(f *testing.F) {
	f.Add([]byte(`{"events":[{"localId":1,"event":{"localCalendarId":3,"title":"A","start":1,"end":2,"rrule":"FREQ=DAILY","duration":"PT1H"}}],"more":true}`))
	f.Add([]byte(`{"events":[{"localId":"s","event":null}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeCalendarEvents(raw, 3, 0, 20)
		if err != nil {
			return
		}
		after := int64(0)
		if len(out.Events) > 20 || out.More && len(out.Events) == 0 {
			t.Fatal("caps")
		}
		for _, l := range out.Events {
			if l.LocalID <= after || l.Event == nil || l.Event.LocalCalendarID != 3 {
				t.Fatal("order")
			}
			after = l.LocalID
			if len(l.Event.Title) > 1024 || !utf8.ValidString(l.Event.Title) || len(l.Event.RRule) > 300 {
				t.Fatal("event caps")
			}
		}
	})
}

func FuzzDecodeCalendarAccounts(f *testing.F) {
	f.Add([]byte(`{"calendars":[{"localId":1,"account":"a","accountType":"LOCAL","name":"Work","synced":true}],"truncated":false}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out, err := deviceapi.DecodeCalendarAccounts(raw)
		if err != nil {
			return
		}
		if len(out.Calendars) > deviceapi.MaxCalendars {
			t.Fatal("cap")
		}
		for _, c := range out.Calendars {
			if c.LocalID < 0 || len(c.Name) > 1024 || len(c.Account) > 1024 {
				t.Fatal("calendar")
			}
		}
	})
}
