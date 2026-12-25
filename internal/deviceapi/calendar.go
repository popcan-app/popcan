package deviceapi

import (
	"context"
	"encoding/json"
	"strconv"
)

const (
	FeatureCalendarAccounts = "calendarAccounts"

	MaxCalendarBatch  = 500
	MaxCalendars      = 200
	maxCalendarField  = 1024
	maxCalendarNote   = 16 << 10
	maxCalendarRule   = 300
	maxCalendarDates  = 4 << 10
	maxCalendarSkips  = 16 << 10
	calendarEventsURI = "content://com.android.calendar/events/"

	// TooLong stands for a rule or dates of an event that are over their limit, since a part of them would mean other times.
	TooLong = "TOO-LONG"
)

// AccountCalendar is a calendar of any account on the phone. Synced is false when the phone does not keep all its events.
type AccountCalendar struct {
	LocalID     int64  `json:"localId"`
	Account     string `json:"account"`
	AccountType string `json:"accountType"`
	Name        string `json:"name"`
	Synced      bool   `json:"synced"`
}

type CalendarAccountsResult struct {
	Calendars []AccountCalendar `json:"calendars"`
	Truncated bool              `json:"truncated"`
}

type CalendarEvent struct {
	LocalCalendarID int64  `json:"localCalendarId"`
	Title           string `json:"title"`
	Description     string `json:"description,omitempty"`
	Location        string `json:"location,omitempty"`
	Start           int64  `json:"start"`
	End             int64  `json:"end,omitempty"`
	AllDay          bool   `json:"allDay,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	RRule           string `json:"rrule,omitempty"`
	RDate           string `json:"rdate,omitempty"`
	Duration        string `json:"duration,omitempty"`
	// ExDate are starts at which the series does not take place. One over its limit is dropped, and its times stay taken.
	ExDate string `json:"exdate,omitempty"`
	Free   bool   `json:"free,omitempty"`
	Status string `json:"status,omitempty"`
	// OriginalID and OriginalStart name the occurrence of a series that this event stands for (feature calendarOccurrences).
	OriginalID    int64 `json:"originalId,omitempty"`
	OriginalStart int64 `json:"originalStart,omitempty"`
}

type ListedCalendarEvent struct {
	LocalID int64          `json:"localId"`
	Event   *CalendarEvent `json:"event"`
}

type CalendarEventsResult struct {
	Events []ListedCalendarEvent `json:"events"`
	More   bool                  `json:"more"`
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

func (c *Client) CalendarAccounts(ctx context.Context) (CalendarAccountsResult, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "calendar.accounts", nil, &raw); err != nil {
		return CalendarAccountsResult{}, err
	}
	return DecodeCalendarAccounts(raw)
}

// CalendarEvents reads the events of one calendar whose ids are above after.
func (c *Client) CalendarEvents(ctx context.Context, calendar, after int64, limit int) (CalendarEventsResult, error) {
	if calendar < 0 || after < 0 || limit < 1 || limit > MaxCalendarBatch {
		return CalendarEventsResult{}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "calendar.events", map[string]int64{"calendar": calendar, "after": after, "limit": int64(limit)}, &raw); err != nil {
		return CalendarEventsResult{}, err
	}
	return DecodeCalendarEvents(raw, calendar, after, limit)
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

// DecodeCalendarAccounts refuses an answer it cannot read in full: a calendar left out in silence would look like free time.
func DecodeCalendarAccounts(raw []byte) (CalendarAccountsResult, error) {
	var out CalendarAccountsResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil || out.Calendars == nil || len(out.Calendars) > MaxCalendars {
		return CalendarAccountsResult{}, ErrProtocol
	}
	seen := map[int64]bool{}
	for i := range out.Calendars {
		c := &out.Calendars[i]
		if c.LocalID < 0 || seen[c.LocalID] {
			return CalendarAccountsResult{}, ErrProtocol
		}
		seen[c.LocalID] = true
		c.Account = truncate(c.Account, maxCalendarField)
		c.AccountType = truncate(c.AccountType, maxCalendarField)
		c.Name = truncate(c.Name, maxCalendarField)
	}
	return out, nil
}

// DecodeCalendarEvents refuses an answer with an event it cannot read, of another calendar or out of order.
func DecodeCalendarEvents(raw []byte, calendar, after int64, limit int) (CalendarEventsResult, error) {
	var out CalendarEventsResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil || out.Events == nil || len(out.Events) > limit || out.More && len(out.Events) == 0 {
		return CalendarEventsResult{}, ErrProtocol
	}
	for _, l := range out.Events {
		e := l.Event
		if l.LocalID <= after || e == nil || e.LocalCalendarID != calendar {
			return CalendarEventsResult{}, ErrProtocol
		}
		after = l.LocalID
		e.Title = truncate(e.Title, maxCalendarField)
		e.Description = truncate(e.Description, maxCalendarNote)
		e.Location = truncate(e.Location, maxCalendarField)
		e.Timezone = truncate(e.Timezone, 64)
		e.Duration = truncate(e.Duration, 40)
		e.RRule = whole(e.RRule, maxCalendarRule)
		e.RDate = whole(e.RDate, maxCalendarDates)
		if len(e.ExDate) > maxCalendarSkips {
			e.ExDate = ""
		}
		switch e.Status {
		case "confirmed", "tentative", "cancelled":
		default:
			e.Status = ""
		}
	}
	return out, nil
}

func whole(s string, limit int) string {
	if len(s) > limit {
		return TooLong
	}
	return s
}
