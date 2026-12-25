package devicesync

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

type fakeDev struct {
	d   fleet.Device
	srv *deviceapitest.Server
	cl  *deviceapi.Client
}

type fakeFleet struct {
	mu  sync.Mutex
	dev *fakeDev
}

func (f *fakeFleet) set(t *testing.T, features ...string) *fakeDev {
	st := deviceapitest.Default()
	st.Features = append(st.Features, features...)
	srv := deviceapitest.New(st)
	cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	d := &fakeDev{d: fleet.Device{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, State: devices.Running, Connected: true, Features: st.Features}, srv: srv, cl: cl}
	f.mu.Lock()
	f.dev = d
	f.mu.Unlock()
	return d
}

func (f *fakeFleet) Get(context.Context) (fleet.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dev == nil {
		return fleet.Device{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, State: devices.Stopped}, nil
	}
	return f.dev.d, nil
}

func (f *fakeFleet) Do(_ context.Context, fn func(*deviceapi.Client) error) error {
	f.mu.Lock()
	d := f.dev
	f.mu.Unlock()
	if d == nil || d.d.State != devices.Running {
		return fleet.ErrNotRunning
	}
	return fn(d.cl)
}

func raw(s string) func(*deviceapitest.Call) (any, error) {
	return func(*deviceapitest.Call) (any, error) { return json.RawMessage(s), nil }
}

func setup(t *testing.T) (*calendar.Service, *Engine, *fakeFleet) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := calendar.New(st, time.Now, time.LoadLocation)
	fl := &fakeFleet{}
	e := New(fl)
	svc.SetSync(e)
	svc.SetOpener(e)
	return svc, e, fl
}

type row struct {
	id    int64
	event string
}

type cal struct {
	id                  int64
	account, kind, name string
	off                 bool
	rows                []row
	err                 error
}

// phoneOf answers for calendars as the phone does, two events a page, and counts the reads of each.
func phoneOf(d *fakeDev, cals func() []cal) map[int64]int {
	reads := map[int64]int{}
	d.srv.Handle("calendar.accounts", func(*deviceapitest.Call) (any, error) {
		out := []map[string]any{}
		for _, c := range cals() {
			out = append(out, map[string]any{"localId": c.id, "account": c.account, "accountType": c.kind, "name": c.name, "synced": !c.off})
		}
		return map[string]any{"calendars": out, "truncated": false}, nil
	})
	d.srv.Handle("calendar.events", func(call *deviceapitest.Call) (any, error) {
		var p struct{ Calendar, After int64 }
		_ = json.Unmarshal(call.Params, &p)
		reads[p.Calendar]++
		for _, c := range cals() {
			if c.id != p.Calendar {
				continue
			}
			if c.err != nil {
				return nil, c.err
			}
			left := slices.DeleteFunc(slices.Clone(c.rows), func(r row) bool { return r.id <= p.After })
			out := []map[string]any{}
			for _, r := range left[:min(2, len(left))] {
				out = append(out, map[string]any{"localId": r.id, "event": json.RawMessage(`{"localCalendarId":` + itoa(int(c.id)) + "," + r.event + "}")})
			}
			return map[string]any{"events": out, "more": len(left) > 2}, nil
		}
		return nil, &deviceapi.Error{Code: "not_found"}
	})
	return reads
}

const (
	first = 1796716800000
	plain = `"title":"Later","start":1796716800000,"end":1796720400000`
)

func names(t *testing.T, svc *calendar.Service) string {
	t.Helper()
	src, err := svc.Sources(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, s := range src {
		out = append(out, s.Name+":"+itoa(s.Count))
	}
	return strings.Join(out, ",")
}

func TestEveryAccountIsReadAndOpened(t *testing.T) {
	svc, _, fl := setup(t)
	ctx := t.Context()
	phone := fl.set(t, deviceapi.FeatureCalendarAccounts)
	reads := phoneOf(phone, func() []cal {
		return []cal{
			{id: 1, account: "Popcan", kind: "app.popcan.device", name: "Mine", rows: []row{
				{10, `"title":"Stand-up","start":1796716800000,"rrule":"freq=weekly;byday=MO","duration":"PT15M","timezone":"Europe/Berlin"`},
				{12, `"title":"Gone","start":1796716800000,"end":1796720400000,"status":"cancelled"`},
				{13, plain},
			}},
			{id: 2, account: "ada@example.com", kind: "com.example", name: "Work", rows: []row{{14, plain}}},
			{id: 3, account: "ada@example.com", kind: "com.example", name: "Empty"},
		}
	})
	var launched map[string]any
	phone.srv.Handle("display.launch", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &launched)
		return map[string]any{"component": "com.android.calendar/.EventInfoActivity"}, nil
	})
	res, err := svc.SyncNow(ctx)
	if err != nil || res.Added != 3 || reads[1] != 2 || reads[2] != 1 {
		t.Fatalf("%+v %v %v", res, err, reads)
	}
	if got := names(t, svc); got != "Mine:2,Work:1" {
		t.Fatal(got)
	}
	if v, err := svc.PhoneCalendars(ctx); err != nil || v.Gap != "" || v.ReadAt == 0 || len(v.Calendars) != 3 {
		t.Fatalf("%+v %v", v, err)
	}
	from := time.UnixMilli(first).Unix()
	rg, _ := svc.Range(ctx, from-60, from+8*86400)
	i := slices.IndexFunc(rg.Events, func(e calendar.CalendarEventItem) bool { return e.Title == "Stand-up" })
	if i < 0 {
		t.Fatalf("%+v", rg.Events)
	}
	standup := rg.Events[i]
	if standup.End-standup.Start != 900 || standup.RRule != "FREQ=WEEKLY;BYDAY=MO" || !standup.OnDevice {
		t.Fatalf("%+v", standup)
	}
	if err := svc.OpenOnDevice(ctx, standup.ID); err != nil || launched["uri"] != "content://com.android.calendar/events/10" {
		t.Fatalf("%v %v", err, launched)
	}
	fl.mu.Lock()
	phone.d.State = devices.Stopped
	fl.mu.Unlock()
	if err := svc.OpenOnDevice(ctx, standup.ID); !errors.Is(err, calendar.ErrAsleep) {
		t.Fatalf("asleep %v", err)
	}
	if res, _ := svc.SyncNow(ctx); res.Removed != 0 {
		t.Fatal("a stopped phone keeps its events")
	}
}

func TestACalendarLeftOutIsNeverRead(t *testing.T) {
	svc, _, fl := setup(t)
	ctx := t.Context()
	cals := []cal{
		{id: 1, account: "a", kind: "LOCAL", name: "Home", rows: []row{{10, plain}}},
		{id: 2, account: "b", kind: "LOCAL", name: "Club", err: &deviceapi.Error{Code: "internal"}},
	}
	reads := phoneOf(fl.set(t, deviceapi.FeatureCalendarAccounts), func() []cal { return cals })
	if err := svc.Refresh(ctx); !errors.Is(err, calendar.ErrUnavailable) {
		t.Fatal(err)
	}
	v, err := svc.PhoneCalendars(ctx)
	if err != nil || v.Gap != calendar.GapCalendars || v.Calendars[1].Gap != calendar.GapUnread || names(t, svc) != "Home:1" {
		t.Fatalf("%+v %v", v, err)
	}
	if v, err = svc.LeaveOut(ctx, v.Calendars[1].Key, true); err != nil || v.Gap != "" || !v.Calendars[1].LeftOut {
		t.Fatalf("%+v %v", v, err)
	}
	before := reads[2]
	if err := svc.Refresh(ctx); err != nil || reads[2] != before {
		t.Fatalf("%v, read %d times more", err, reads[2]-before)
	}
	cals[1] = cal{id: 2, account: "b", kind: "LOCAL", name: "Another one", err: cals[1].err}
	if err := svc.Refresh(ctx); err == nil {
		t.Error("a new calendar with the id of one that was left out is left out too")
	}
}

func TestACalendarWhoseEventsAreNotOnThePhoneIsNotFree(t *testing.T) {
	svc, _, fl := setup(t)
	phoneOf(fl.set(t, deviceapi.FeatureCalendarAccounts), func() []cal {
		return []cal{{id: 1, account: "a", kind: "com.example", name: "Work", off: true, rows: []row{{10, plain}}}}
	})
	if _, err := svc.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v, err := svc.PhoneCalendars(t.Context()); err != nil || v.Gap != calendar.GapCalendars || v.Calendars[0].Gap != calendar.GapOff || names(t, svc) != "Work:1" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestHostileDevice(t *testing.T) {
	svc, _, fl := setup(t)
	ctx := t.Context()
	d := fl.set(t, deviceapi.FeatureCalendarAccounts)
	d.srv.Handle("calendar.accounts", raw(`{"calendars":[{"localId":1,"name":"\u202eabc","synced":true}]}`))
	calls := 0
	d.srv.Handle("calendar.events", func(c *deviceapitest.Call) (any, error) {
		calls++
		var p struct{ After int }
		_ = json.Unmarshal(c.Params, &p)
		if p.After >= Batch*3 {
			return map[string]any{"events": []any{}, "more": false}, nil
		}
		out := make([]string, Batch)
		for i := range out {
			out[i] = `{"localId":` + itoa(p.After+i+1) + `,"event":{"localCalendarId":1,"title":"` + strings.Repeat("\u202e", 10) + `x","start":1796716800000,"end":1796720400000}}`
		}
		return json.RawMessage(`{"events":[` + strings.Join(out, ",") + `],"more":true}`), nil
	})
	d.srv.Handle("display.launch", func(*deviceapitest.Call) (any, error) {
		return nil, &deviceapi.Error{Code: "not_found"}
	})
	if res, err := svc.SyncNow(ctx); err != nil || res.Added != Batch*3 {
		t.Fatalf("%+v %v", res, err)
	}
	from := time.UnixMilli(first).Unix()
	rg, _ := svc.Range(ctx, from-60, from+60)
	if len(rg.Events) == 0 || strings.ContainsRune(rg.Events[0].Title+rg.Events[0].Calendar, '\u202e') {
		t.Fatalf("%+v", rg.Events[:min(1, len(rg.Events))])
	}
	if err := svc.OpenOnDevice(ctx, rg.Events[0].ID); !errors.Is(err, calendar.ErrNoApp) {
		t.Fatal(err)
	}
	d.srv.Handle("display.launch", func(*deviceapitest.Call) (any, error) {
		return nil, &deviceapi.Error{Code: "rejected"}
	})
	if err := svc.OpenOnDevice(ctx, rg.Events[0].ID); !errors.Is(err, calendar.ErrOpenFailed) {
		t.Fatal(err)
	}
}

func TestAPhoneWithoutAnEndIsStoppedAndCountsAsFull(t *testing.T) {
	_, e, fl := setup(t)
	d := fl.set(t, deviceapi.FeatureCalendarAccounts)
	d.srv.Handle("calendar.accounts", raw(`{"calendars":[{"localId":1,"name":"Work","synced":true}]}`))
	calls := 0
	d.srv.Handle("calendar.events", func(c *deviceapitest.Call) (any, error) {
		calls++
		var p struct{ After int }
		_ = json.Unmarshal(c.Params, &p)
		out := make([]string, Batch)
		for i := range out {
			out[i] = `{"localId":` + itoa(p.After+i+1) + `,"event":{"localCalendarId":1,"start":1}}`
		}
		return json.RawMessage(`{"events":[` + strings.Join(out, ",") + `],"more":true}`), nil
	})
	if _, err := e.Read(t.Context(), nil); !errors.Is(err, calendar.ErrFull) || calls > calendar.MaxEvents/Batch+1 {
		t.Fatalf("%v after %d calls", err, calls)
	}
	d.srv.Handle("calendar.accounts", raw(`{"calendars":[],"truncated":true}`))
	if _, err := e.Read(t.Context(), nil); !errors.Is(err, calendar.ErrFull) {
		t.Fatal(err)
	}
}

func TestSilentDeviceDoesNotHoldThePass(t *testing.T) {
	svc, e, fl := setup(t)
	e.wait = 50 * time.Millisecond
	ctx := t.Context()
	silent := fl.set(t, deviceapi.FeatureCalendarAccounts)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	silent.srv.Handle("calendar.accounts", func(*deviceapitest.Call) (any, error) {
		<-release
		return nil, nil
	})
	res, err := svc.SyncNow(ctx)
	if err != nil || res.Added != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestARefreshSaysWhenThePhoneWasNotRead(t *testing.T) {
	svc, e, fl := setup(t)
	e.wait = 50 * time.Millisecond
	gap := func() string {
		v, err := svc.PhoneCalendars(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return v.Gap
	}
	if err := svc.Refresh(t.Context()); !errors.Is(err, calendar.ErrUnavailable) || gap() != calendar.GapUnread {
		t.Fatalf("a stopped phone: %v %s", err, gap())
	}
	fl.set(t, "calendar")
	if err := svc.Refresh(t.Context()); !errors.Is(err, calendar.ErrUnavailable) || gap() != calendar.GapUpdate {
		t.Fatalf("a phone that lists only Popcan's own calendars: %v %s", err, gap())
	}
	d := fl.set(t, deviceapi.FeatureCalendarAccounts)
	d.srv.Handle("calendar.accounts", func(*deviceapitest.Call) (any, error) { return nil, errors.New("broken") })
	if err := svc.Refresh(t.Context()); !errors.Is(err, calendar.ErrUnavailable) {
		t.Fatalf("a phone that fails: %v", err)
	}
	d.srv.Handle("calendar.accounts", raw(`{"calendars":[]}`))
	if err := svc.Refresh(t.Context()); err != nil || gap() != "" {
		t.Fatalf("a phone without calendars: %v %s", err, gap())
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
