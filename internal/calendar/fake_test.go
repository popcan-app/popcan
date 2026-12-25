package calendar

import (
	"context"
	"sync"
)

type FakeSync struct {
	mu        sync.Mutex
	Calendars []DeviceCalendar
	Err       error
}

func (f *FakeSync) Read(_ context.Context, leftOut map[string]bool) ([]DeviceCalendar, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]DeviceCalendar(nil), f.Calendars...)
	for i, c := range out {
		if leftOut[c.Key] {
			out[i].LeftOut, out[i].Events = true, nil
		}
	}
	return out, f.Err
}
