package devicesync

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ical"
)

const (
	FeatureCalendar = "calendar"
	Batch           = deviceapi.MaxCalendarBatch
	maxRounds       = calendar.MaxEvents/Batch + 2
	fallbackName    = "Phone"
	DeviceWait      = 2 * time.Minute
)

type Fleet interface {
	Get(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
}

type Engine struct {
	fl   Fleet
	wait time.Duration
}

func New(fl Fleet) *Engine { return &Engine{fl: fl, wait: DeviceWait} }

func eligible(d fleet.Device) bool {
	return d.Connected && d.State == devices.Running && slices.Contains(d.Features, FeatureCalendar)
}

func (e *Engine) Pull(ctx context.Context) ([]calendar.DeviceCalendar, error) {
	cals, err := e.Read(ctx)
	if errors.Is(err, calendar.ErrAsleep) || errors.Is(err, calendar.ErrUnavailable) {
		return nil, nil
	}
	return cals, err
}

// Read is Pull for a caller that must know: a phone whose calendar could not be read is an error. A phone without a calendar has nothing to read.
func (e *Engine) Read(ctx context.Context) ([]calendar.DeviceCalendar, error) {
	d, err := e.fl.Get(ctx)
	if err != nil {
		return nil, err
	}
	if !d.Connected || d.State != devices.Running {
		return nil, calendar.ErrAsleep
	}
	if !eligible(d) {
		return nil, nil
	}
	var cals []calendar.DeviceCalendar
	dctx, cancel := context.WithTimeout(ctx, e.wait)
	err = e.fl.Do(dctx, func(c *deviceapi.Client) error {
		var err error
		cals, err = pullDevice(dctx, c)
		return err
	})
	cancel()
	if err != nil {
		return nil, calendar.ErrUnavailable
	}
	return cals, nil
}

func pullDevice(ctx context.Context, c *deviceapi.Client) ([]calendar.DeviceCalendar, error) {
	infos, err := c.CalendarCalendars(ctx)
	if err != nil {
		return nil, err
	}
	names := map[deviceapi.Ref]string{}
	byName := map[string]*calendar.DeviceCalendar{}
	add := func(name string) *calendar.DeviceCalendar {
		if dc, ok := byName[name]; ok {
			return dc
		}
		dc := &calendar.DeviceCalendar{Name: name}
		byName[name] = dc
		return dc
	}
	for _, in := range infos {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = fallbackName
		}
		names[in.LocalID] = name
		add(name)
	}
	total := 0
	for round := 0; round < maxRounds && total < calendar.MaxEvents; round++ {
		page, err := c.CalendarList(ctx, total, Batch)
		if err != nil {
			return nil, err
		}
		for _, le := range page.Events {
			ev, ok := convert(le)
			if !ok {
				continue
			}
			name, ok := names[le.Event.LocalCalendarID]
			if !ok {
				name = fallbackName
			}
			dc := add(name)
			dc.Events = append(dc.Events, ev)
		}
		total += len(page.Events)
		if len(page.Events) == 0 || total >= page.Total {
			break
		}
	}
	if len(byName) == 0 {
		add(fallbackName)
	}
	order := make([]string, 0, len(byName))
	for n := range byName {
		order = append(order, n)
	}
	slices.Sort(order)
	out := make([]calendar.DeviceCalendar, 0, len(order))
	for _, n := range order {
		out = append(out, *byName[n])
	}
	return out, nil
}

func convert(le deviceapi.ListedCalendarEvent) (calendar.DeviceEvent, bool) {
	e := le.Event
	if e == nil || e.Status == "cancelled" || !deviceapi.NumericRef(le.LocalID) {
		return calendar.DeviceEvent{}, false
	}
	start := time.UnixMilli(e.Start).UTC()
	end := start
	switch {
	case e.End > 0:
		end = time.UnixMilli(e.End).UTC()
	case e.Duration != "":
		if d, ok := ical.ParseDuration(e.Duration); ok {
			end = start.Add(d)
		}
	}
	return calendar.DeviceEvent{
		UID:      "l:" + string(le.LocalID),
		Title:    e.Title,
		Location: e.Location,
		Note:     e.Description,
		Start:    start,
		End:      end,
		AllDay:   e.AllDay,
		RRule:    strings.ToUpper(e.RRule),
		Zone:     e.Timezone,
		LocalID:  string(le.LocalID),
	}, true
}

func (e *Engine) Open(ctx context.Context, localID string) error {
	d, err := e.fl.Get(ctx)
	if err != nil {
		return err
	}
	if !d.Connected || d.State != devices.Running {
		return calendar.ErrAsleep
	}
	err = e.fl.Do(ctx, func(c *deviceapi.Client) error {
		_, err := c.OpenCalendarEvent(ctx, 0, deviceapi.Ref(localID))
		return err
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fleet.ErrNotRunning):
		return calendar.ErrAsleep
	case deviceapi.Code(err) == "not_found":
		return calendar.ErrNoApp
	}
	return calendar.ErrOpenFailed
}
