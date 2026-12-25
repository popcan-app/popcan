package devicesync

import (
	"context"
	"encoding/json"
	"errors"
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

func TestMirrorAndOpen(t *testing.T) {
	svc, _, fl := setup(t)
	ctx := t.Context()
	phone := fl.set(t, FeatureCalendar)
	phone.srv.Handle("calendar.calendars", raw(`{"calendars":[{"localId":1,"name":"Work","visible":true},{"localId":2,"name":"Empty"}]}`))
	var offsets []int
	phone.srv.Handle("calendar.list", func(c *deviceapitest.Call) (any, error) {
		var p struct{ Offset, Limit int }
		_ = json.Unmarshal(c.Params, &p)
		offsets = append(offsets, p.Offset)
		if p.Offset == 0 {
			return json.RawMessage(`{"events":[
				{"localId":10,"event":{"localCalendarId":1,"title":"Stand-up","start":1796716800000,"rrule":"freq=weekly;byday=MO","duration":"PT15M"}},
				{"localId":11,"event":{"localCalendarId":9,"title":"Orphan","start":1796716800000,"end":1796720400000}},
				{"localId":12,"event":{"localCalendarId":1,"title":"Gone","start":1796716800000,"end":1796720400000,"status":"cancelled"}},
				{"localId":"s1","event":{"localCalendarId":1,"title":"String ref","start":1796716800000,"end":1796720400000}}
			],"total":5}`), nil
		}
		return json.RawMessage(`{"events":[{"localId":13,"event":{"localCalendarId":1,"title":"Later","start":1796716800000,"end":1796720400000}}],"total":5}`), nil
	})
	var launched map[string]any
	phone.srv.Handle("display.launch", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &launched)
		return map[string]any{"component": "com.android.calendar/.EventInfoActivity"}, nil
	})
	res, err := svc.SyncNow(ctx)
	if err != nil || res.Added != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(offsets) != 2 || offsets[1] != 4 {
		t.Fatalf("paging %v", offsets)
	}
	src, _ := svc.Sources(ctx)
	names := []string{}
	for _, s := range src {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "Phone,Work" {
		t.Fatalf("%v", names)
	}
	from := time.UnixMilli(1796716800000).Unix()
	rg, _ := svc.Range(ctx, from-60, from+8*86400)
	var standup calendar.CalendarEventItem
	for _, e := range rg.Events {
		if e.Title == "Stand-up" && standup.ID == "" {
			standup = e
		}
	}
	if time.Unix(standup.Start, 0).UTC().Weekday() != time.Monday {
		t.Fatalf("weekly occurrence not on Monday: %+v", standup)
	}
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

func TestHostileDevice(t *testing.T) {
	svc, _, fl := setup(t)
	ctx := t.Context()
	d := fl.set(t, FeatureCalendar)
	d.srv.Handle("calendar.calendars", raw(`{"calendars":[]}`))
	calls := 0
	d.srv.Handle("calendar.list", func(*deviceapitest.Call) (any, error) {
		calls++
		return json.RawMessage(`{"events":[{"localId":` + itoa(calls) + `,"event":{"title":"` + strings.Repeat("\u202e", 10) + `x","start":1796716800000,"end":1796720400000}}],"total":1000000000}`), nil
	})
	d.srv.Handle("display.launch", func(*deviceapitest.Call) (any, error) {
		return nil, &deviceapi.Error{Code: "not_found"}
	})
	res, err := svc.SyncNow(ctx)
	if err != nil {
		t.Fatalf("%+v %v", res, err)
	}
	if calls > maxRounds {
		t.Fatalf("unbounded paging: %d calls", calls)
	}
	rg, _ := svc.Range(ctx, time.UnixMilli(1796716800000).Unix()-60, time.UnixMilli(1796716800000).Unix()+60)
	if len(rg.Events) == 0 || strings.ContainsRune(rg.Events[0].Title, '\u202e') {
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

func TestSilentDeviceDoesNotHoldThePass(t *testing.T) {
	svc, e, fl := setup(t)
	e.wait = 50 * time.Millisecond
	ctx := t.Context()
	silent := fl.set(t, FeatureCalendar)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	silent.srv.Handle("calendar.calendars", func(*deviceapitest.Call) (any, error) {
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
	if err := svc.Refresh(t.Context()); !errors.Is(err, calendar.ErrUnavailable) {
		t.Fatalf("a stopped phone: %v", err)
	}
	fl.set(t)
	if err := svc.Refresh(t.Context()); err != nil {
		t.Fatalf("a phone without a calendar: %v", err)
	}
	fl.set(t, FeatureCalendar).srv.Handle("calendar.calendars", func(*deviceapitest.Call) (any, error) { return nil, errors.New("broken") })
	if err := svc.Refresh(t.Context()); !errors.Is(err, calendar.ErrUnavailable) {
		t.Fatalf("a phone that fails: %v", err)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
