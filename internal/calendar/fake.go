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

func (f *FakeSync) Pull(context.Context) ([]DeviceCalendar, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]DeviceCalendar(nil), f.Calendars...), f.Err
}
