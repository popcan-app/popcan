package deviceapi

import (
	"context"
	"encoding/json"
	"strconv"
)

const (
	MaxCalendarBatch  = 500
	MaxCalendars      = 200
	maxCalendarField  = 1024
	maxCalendarRRule  = 300
	maxCalendarListed = 1 << 20
	maxReminders      = 50
	calendarEventsURI = "content://com.android.calendar/events/"
)

type DeviceCalendarInfo struct {
	LocalID  Ref    `json:"localId"`
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Color    string `json:"color,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Visible  bool   `json:"visible"`
	ReadOnly bool   `json:"readOnly"`
}

type CalendarEvent struct {
	ID              string `json:"id,omitempty"`
	Version         string `json:"version,omitempty"`
	Calendar        string `json:"calendar,omitempty"`
	LocalCalendarID Ref    `json:"localCalendarId,omitempty"`
	Title           string `json:"title"`
	Description     string `json:"description,omitempty"`
	Location        string `json:"location,omitempty"`
	Start           int64  `json:"start"`
	End             int64  `json:"end,omitempty"`
	AllDay          bool   `json:"allDay,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	RRule           string `json:"rrule,omitempty"`
	Duration        string `json:"duration,omitempty"`
	Status          string `json:"status,omitempty"`
	Reminders       []int  `json:"reminders,omitempty"`
}

type ListedCalendarEvent struct {
	LocalID Ref            `json:"localId"`
	ID      string         `json:"id,omitempty"`
	Version string         `json:"version,omitempty"`
	Event   *CalendarEvent `json:"event,omitempty"`
}

type CalendarListResult struct {
	Events []ListedCalendarEvent `json:"events"`
	Total  int                   `json:"total"`
}

func NumericRef(r Ref) bool {
	if r == "" || len(r) > 19 {
		return false
	}
	_, err := strconv.ParseUint(string(r), 10, 63)
	return err == nil
}

func CalendarEventURI(localID Ref) (string, bool) {
	if !NumericRef(localID) {
		return "", false
	}
	return calendarEventsURI + string(localID), true
}

func (c *Client) CalendarCalendars(ctx context.Context) ([]DeviceCalendarInfo, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "calendar.calendars", nil, &raw); err != nil {
		return []DeviceCalendarInfo{}, err
	}
	return DecodeCalendarCalendars(raw)
}

func (c *Client) CalendarList(ctx context.Context, offset, limit int) (CalendarListResult, error) {
	if offset < 0 || offset > maxCalendarListed || limit < 1 || limit > MaxCalendarBatch {
		return CalendarListResult{Events: []ListedCalendarEvent{}}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "calendar.list", map[string]int{"offset": offset, "limit": limit}, &raw); err != nil {
		return CalendarListResult{Events: []ListedCalendarEvent{}}, err
	}
	return DecodeCalendarList(raw, limit)
}

func (c *Client) OpenCalendarEvent(ctx context.Context, display int, localID Ref) (string, error) {
	uri, ok := CalendarEventURI(localID)
	if !ok || display < 0 {
		return "", ErrInvalid
	}
	var out struct {
		Component string `json:"component"`
	}
	err := c.Call(ctx, "display.launch", map[string]any{"display": display, "uri": uri, "newTask": true}, &out)
	return truncate(out.Component, 512), err
}

func DecodeCalendarCalendars(raw []byte) ([]DeviceCalendarInfo, error) {
	var out struct {
		Calendars []DeviceCalendarInfo `json:"calendars"`
	}
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return []DeviceCalendarInfo{}, ErrProtocol
	}
	keep := make([]DeviceCalendarInfo, 0, min(len(out.Calendars), MaxCalendars))
	seen := map[Ref]bool{}
	for _, cal := range out.Calendars {
		if len(keep) == MaxCalendars {
			break
		}
		if !ValidRef(cal.LocalID) || seen[cal.LocalID] {
			continue
		}
		seen[cal.LocalID] = true
		cal.ID = truncate(cal.ID, maxContactID)
		cal.Name = truncate(cal.Name, maxCalendarField)
		cal.Color = truncate(cal.Color, 16)
		cal.Timezone = truncate(cal.Timezone, 64)
		keep = append(keep, cal)
	}
	return keep, nil
}

func sanitizeCalendarEvent(e *CalendarEvent) *CalendarEvent {
	if e == nil {
		return nil
	}
	out := *e
	out.ID = truncate(out.ID, maxContactID)
	out.Version = truncate(out.Version, maxContactID)
	out.Calendar = truncate(out.Calendar, maxContactID)
	if !ValidRef(out.LocalCalendarID) {
		out.LocalCalendarID = ""
	}
	out.Title = truncate(out.Title, maxCalendarField)
	out.Description = truncate(out.Description, MaxContactString)
	out.Location = truncate(out.Location, maxCalendarField)
	out.Timezone = truncate(out.Timezone, 64)
	out.RRule = truncate(out.RRule, maxCalendarRRule)
	out.Duration = truncate(out.Duration, 32)
	switch out.Status {
	case "confirmed", "tentative", "cancelled":
	default:
		out.Status = ""
	}
	out.Reminders = capSlice(out.Reminders, maxReminders)
	return &out
}

func DecodeCalendarList(raw []byte, limit int) (CalendarListResult, error) {
	var out CalendarListResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return CalendarListResult{Events: []ListedCalendarEvent{}}, ErrProtocol
	}
	limit = min(max(limit, 1), MaxCalendarBatch)
	keep := make([]ListedCalendarEvent, 0, min(len(out.Events), limit))
	seen := map[Ref]bool{}
	for _, e := range out.Events {
		if len(keep) == limit {
			break
		}
		if !ValidRef(e.LocalID) || seen[e.LocalID] || e.Event == nil {
			continue
		}
		seen[e.LocalID] = true
		e.ID = truncate(e.ID, maxContactID)
		e.Version = truncate(e.Version, maxContactID)
		e.Event = sanitizeCalendarEvent(e.Event)
		keep = append(keep, e)
	}
	out.Events = keep
	out.Total = min(max(out.Total, 0), maxCalendarListed)
	return out, nil
}
