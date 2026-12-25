package calendar

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestARepeatingEventKeepsItsHourAcrossAChangeOfClocks(t *testing.T) {
	t.Parallel()
	s := svc(t)
	start := time.Date(2027, 3, 18, 13, 0, 0, 0, time.UTC).Unix()
	it, err := s.Create(t.Context(), CalendarInput{Title: "Call", Start: start, End: start + 3600, RRule: "FREQ=WEEKLY", Zone: "Europe/Berlin"})
	if err != nil || it.Zone != "Europe/Berlin" {
		t.Fatalf("%+v %v", it, err)
	}
	from := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	busy, err := s.BusyIn(t.Context(), s.st.Q, from.Unix(), from.Unix()+86400)
	if err != nil || len(busy) != 1 || busy[0].Start != from.Unix()+12*3600 {
		t.Fatalf("%+v %v", busy, err)
	}
	if it, err := s.Create(t.Context(), CalendarInput{Title: "Day", Start: 0, End: 86400, AllDay: true, Zone: "Europe/Berlin"}); err != nil || it.Zone != "" {
		t.Fatalf("%+v %v", it, err)
	}
	if it, err := s.Create(t.Context(), CalendarInput{Title: "Odd", Start: start, End: start, Zone: "../../etc"}); err != nil || it.Zone != "" {
		t.Fatalf("%+v %v", it, err)
	}
	if it, err := s.Create(t.Context(), CalendarInput{Title: "Odd", Start: start, End: start, Zone: "Local"}); err != nil || it.Zone != "" {
		t.Fatalf("%+v %v", it, err)
	}
	if _, err := s.Zone("Local"); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
}

// slowPhone answers each read with what the phone holds when the read begins.
type slowPhone struct {
	mu     sync.Mutex
	events []DeviceEvent
	reads  int
	err    error
	begun  chan struct{}
	gate   chan struct{}
}

func (p *slowPhone) Pull(ctx context.Context) ([]DeviceCalendar, error) { return p.Read(ctx) }

func (p *slowPhone) Read(context.Context) ([]DeviceCalendar, error) {
	p.mu.Lock()
	p.reads++
	out, err := []DeviceCalendar{{Name: "Phone", Events: append([]DeviceEvent{}, p.events...)}}, p.err
	begun, gate := p.begun, p.gate
	p.mu.Unlock()
	if gate != nil {
		begun <- struct{}{}
		<-gate
	}
	return out, err
}

func TestAnOlderReadOfThePhoneNeverHidesANewerOne(t *testing.T) {
	t.Parallel()
	s := svc(t)
	p := &slowPhone{begun: make(chan struct{}, 2), gate: make(chan struct{})}
	s.SetSync(p)
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = s.SyncNow(t.Context()) })
	<-p.begun
	at := time.Unix(day, 0).UTC()
	p.mu.Lock()
	p.events = []DeviceEvent{{UID: "l:1", Title: "New", Start: at, End: at.Add(time.Hour), LocalID: "1"}}
	p.mu.Unlock()
	wg.Go(func() {
		if err := s.Refresh(t.Context()); err != nil {
			t.Error(err)
		}
	})
	close(p.gate)
	wg.Wait()
	if n := s.Count(t.Context()); n != 1 || p.reads != 2 {
		t.Fatalf("%d events after %d reads", n, p.reads)
	}
	p.err = errors.New("away")
	if err := s.Refresh(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.reading <- struct{}{}
	if err := s.Refresh(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestAnOddEventOfThePhoneStillTakesItsTime(t *testing.T) {
	t.Parallel()
	s := svc(t)
	at := time.Unix(day, 0).UTC()
	s.SetSync(&slowPhone{events: []DeviceEvent{
		{UID: "l:1", Start: at, End: at.Add(time.Hour), LocalID: "1"},
		{UID: "l:2", Title: "Odd rule", Start: at, End: at.Add(time.Hour), RRule: "FREQ=HOURLY", LocalID: "2"},
		{UID: "l:3", Title: "A day without an end", Start: at, End: at, AllDay: true, LocalID: "3"},
	}})
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if busy, err := s.BusyIn(t.Context(), s.st.Q, day, day+60); err != nil || len(busy) != 3 {
		t.Fatalf("%+v %v", busy, err)
	}
}
