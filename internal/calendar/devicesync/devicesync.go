package devicesync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ical"
)

const (
	Batch      = deviceapi.MaxCalendarBatch
	DeviceWait = 2 * time.Minute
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

// Read reads every calendar on the phone except the events of those left out.
func (e *Engine) Read(ctx context.Context, leftOut map[string]bool) ([]calendar.DeviceCalendar, error) {
	d, err := e.fl.Get(ctx)
	if err != nil {
		return nil, err
	}
	if !d.Connected || d.State != devices.Running {
		return nil, calendar.ErrAsleep
	}
	if !slices.Contains(d.Features, deviceapi.FeatureCalendarAccounts) {
		return nil, calendar.ErrOldPhone
	}
	var cals []calendar.DeviceCalendar
	dctx, cancel := context.WithTimeout(ctx, e.wait)
	defer cancel()
	err = e.fl.Do(dctx, func(c *deviceapi.Client) error {
		var err error
		cals, err = pull(dctx, c, leftOut)
		return err
	})
	switch {
	case errors.Is(err, calendar.ErrFull):
		return nil, calendar.ErrFull
	case err != nil:
		return nil, calendar.ErrUnavailable
	}
	return cals, nil
}

func pull(ctx context.Context, c *deviceapi.Client, leftOut map[string]bool) ([]calendar.DeviceCalendar, error) {
	all, err := c.CalendarAccounts(ctx)
	if err != nil {
		return nil, err
	}
	if all.Truncated {
		return nil, calendar.ErrFull
	}
	out := make([]calendar.DeviceCalendar, 0, len(all.Calendars))
	total := 0
	for _, a := range all.Calendars {
		dc := calendar.DeviceCalendar{Key: keyOf(a), Name: a.Name, Account: a.Account}
		if leftOut[dc.Key] {
			dc.LeftOut = true
			out = append(out, dc)
			continue
		}
		dc.Events, err = events(ctx, c, a.LocalID, calendar.MaxEvents-total)
		switch {
		case err == nil:
			if !a.Synced {
				dc.Gap = calendar.GapOff
			}
		case deviceapi.Code(err) == "not_found":
			continue
		case errors.Is(err, deviceapi.ErrProtocol) || deviceapi.Code(err) != "" && ctx.Err() == nil:
			dc.Gap = calendar.GapUnread
		default:
			return nil, err
		}
		total += len(dc.Events)
		out = append(out, dc)
	}
	return out, nil
}

// keyOf names a calendar for as long as it is the same one: Android may give the id of a deleted calendar to a new one.
func keyOf(a deviceapi.AccountCalendar) string {
	b, _ := json.Marshal([]string{strconv.FormatInt(a.LocalID, 10), a.AccountType, a.Account, a.Name})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func events(ctx context.Context, c *deviceapi.Client, cal int64, room int) ([]calendar.DeviceEvent, error) {
	var out []calendar.DeviceEvent
	after, read := int64(0), 0
	moved := map[int64][]time.Time{}
	for {
		page, err := c.CalendarEvents(ctx, cal, after, Batch)
		if err != nil {
			return nil, err
		}
		if read += len(page.Events); read > room {
			return nil, calendar.ErrFull
		}
		for _, l := range page.Events {
			after = l.LocalID
			if l.Event.OriginalID > 0 && l.Event.OriginalID != l.LocalID {
				moved[l.Event.OriginalID] = append(moved[l.Event.OriginalID], time.UnixMilli(l.Event.OriginalStart))
			}
			if l.Event.Status != "cancelled" {
				out = append(out, convert(l))
			}
		}
		if !page.More {
			for i := range out {
				id, _ := strconv.ParseInt(out[i].LocalID, 10, 64)
				out[i].Except = append(out[i].Except, moved[id]...)
			}
			return out, nil
		}
	}
}

func convert(l deviceapi.ListedCalendarEvent) calendar.DeviceEvent {
	e, id := l.Event, strconv.FormatInt(l.LocalID, 10)
	start := time.UnixMilli(e.Start).UTC()
	end, known := start, e.AllDay && e.Duration == ""
	if e.End != 0 {
		end, known = time.UnixMilli(e.End).UTC(), true
	} else if d, ok := ical.ParseDuration(e.Duration); ok {
		end, known = start.Add(d), true
	}
	return calendar.DeviceEvent{
		UID: "l:" + id, Title: e.Title, Location: e.Location, Note: e.Description, Start: start, End: end, AllDay: e.AllDay,
		RRule: strings.ToUpper(e.RRule), Zone: e.Timezone, LocalID: id, Dates: e.RDate, Except: ical.ParseDates(e.ExDate, time.LoadLocation), NoEnd: !known, Free: e.Free,
	}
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
