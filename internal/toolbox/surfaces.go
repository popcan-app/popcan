package toolbox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/msgscan"
)

type Inbox interface {
	List(ctx context.Context, f inbox.Filter, cursor string, limit int) ([]inbox.InboxItem, string, error)
	MarkDone(ctx context.Context, id string) error
}

const (
	maxListed   = 50
	defaultDays = 14
	maxDays     = 366
)

func surfaceTools(d Deps) []Tool {
	var out []Tool
	if d.Calendar != nil {
		out = append(out, calendarTools(d)...)
	}
	if d.Contacts != nil {
		out = append(out, contactTools(d)...)
	}
	if d.Inbox != nil {
		out = append(out, inboxTools(d)...)
	}
	for i := range out {
		out[i] = liteOnly(out[i])
	}
	return out
}

func (d Deps) zone() *time.Location {
	if d.Zone == nil {
		return time.Local
	}
	return d.Zone
}

// moment reads a date or a time. A date is the midnight the Calendar keeps all-day events at, or the server's.
func (d Deps) moment(s string, allDay bool) (int64, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil && !allDay {
		return t.Unix(), nil
	}
	if allDay {
		day, _, _ := strings.Cut(s, "T")
		if t, err := time.Parse(time.DateOnly, day); err == nil {
			return t.Unix(), nil
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly} {
		if t, err := time.ParseInLocation(layout, s, d.zone()); err == nil && !allDay {
			return t.Unix(), nil
		}
	}
	return 0, fmt.Errorf("%w: write a time like 2026-12-20T15:00, or a day like 2026-12-20", ErrArgs)
}

type eventView struct {
	ID       string `json:"id"`
	Calendar string `json:"calendar"`
	Title    string `json:"title"`
	Start    string `json:"start"`
	End      string `json:"end"`
	AllDay   bool   `json:"allDay,omitempty"`
	Location string `json:"location,omitempty"`
	Note     string `json:"note,omitempty"`
	Repeats  string `json:"repeats,omitempty"`
	// OneID names this one time of an event that repeats.
	OneID string `json:"oneId,omitempty"`
	// OnPhone events belong to an app on the phone and are only read here.
	OnPhone bool `json:"onPhone,omitempty"`
}

func (d Deps) eventView(it calendar.CalendarEventItem) eventView {
	v := eventView{ID: it.EventID, Calendar: it.Calendar, Title: it.Title, AllDay: it.AllDay, Location: it.Location, Note: it.Note, Repeats: it.RRule, OnPhone: it.Source == "device"}
	if it.Repeats && it.ID != it.EventID {
		v.OneID = it.ID
	}
	if it.AllDay {
		v.Start, v.End = time.Unix(it.Start, 0).UTC().Format(time.DateOnly), time.Unix(it.End, 0).UTC().Format(time.DateOnly)
	} else {
		v.Start, v.End = time.Unix(it.Start, 0).In(d.zone()).Format(time.RFC3339), time.Unix(it.End, 0).In(d.zone()).Format(time.RFC3339)
	}
	if it.Booked {
		v.Title, v.Location, v.Note = "A booking", "", fromVisitors(it.Title+"\n"+it.Location+"\n"+it.Note)
	}
	return v
}

type eventArgs struct {
	ID       string  `json:"id"`
	Title    *string `json:"title"`
	Start    *string `json:"start"`
	End      *string `json:"end"`
	AllDay   *bool   `json:"allDay"`
	Location *string `json:"location"`
	Note     *string `json:"note"`
	Repeats  *string `json:"repeats"`
	Calendar *string `json:"calendar"`
}

func set[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

func (d Deps) saveEvent(ctx context.Context, a eventArgs) (calendar.CalendarEventItem, error) {
	in, etag := calendar.CalendarInput{}, ""
	if a.ID != "" {
		old, err := d.Calendar.Get(ctx, a.ID)
		if err != nil {
			return old, err
		}
		etag = old.ETag
		in = calendar.CalendarInput{Calendar: old.Calendar, Title: old.Title, Location: old.Location, Note: old.Note, Start: old.Start, End: old.End, AllDay: old.AllDay, RRule: old.RRule, Zone: old.Zone}
		if a.AllDay != nil && *a.AllDay != old.AllDay && (a.Start == nil || a.End == nil) {
			return old, fmt.Errorf("%w: give start and end when allDay changes", ErrArgs)
		}
	} else if a.Title == nil || a.Start == nil {
		return calendar.CalendarEventItem{}, fmt.Errorf("%w: a new event needs title and start", ErrArgs)
	}
	set(&in.Title, a.Title)
	set(&in.Location, a.Location)
	set(&in.Note, a.Note)
	set(&in.RRule, a.Repeats)
	if in.RRule != "" && in.Zone == "" && (a.ID == "" || a.Repeats != nil) {
		in.Zone = d.zone().String()
	}
	set(&in.Calendar, a.Calendar)
	set(&in.AllDay, a.AllDay)
	length := in.End - in.Start
	if a.ID == "" {
		length = int64(time.Hour / time.Second)
		if in.AllDay {
			length *= 24
		}
	}
	if a.Start != nil {
		at, err := d.moment(*a.Start, in.AllDay)
		if err != nil {
			return calendar.CalendarEventItem{}, err
		}
		in.Start, in.End = at, at+length
	}
	if a.End != nil {
		at, err := d.moment(*a.End, in.AllDay)
		if err != nil {
			return calendar.CalendarEventItem{}, err
		}
		in.End = at
	}
	if a.ID != "" {
		return d.Calendar.Update(ctx, a.ID, calendar.CalendarChange{CalendarInput: in, ETag: etag})
	}
	return d.Calendar.Create(ctx, in)
}

func calendarTools(d Deps) []Tool {
	when := "A time like 2026-12-20T15:00 (the server's time zone unless you add an offset), or a day like 2026-12-20 for an all-day event"
	return []Tool{
		{
			Name: "calendar_list", Scope: "calendar.read",
			Description: "List the owner's Calendar events between two moments, repeating ones expanded. onPhone events belong to an app on the phone and cannot be changed here." + untrustedNote,
			Schema: obj(map[string]prop{
				"from":     str("First day or moment; today by default", 40),
				"days":     integer("How many days from then; default 14", 1, maxDays),
				"calendar": str("Only events of the calendar with this name", 100),
			}),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					From     string `json:"from"`
					Days     int    `json:"days"`
					Calendar string `json:"calendar"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				now := time.Now().In(d.zone())
				from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, d.zone()).Unix()
				if in.From != "" {
					if from, err = d.moment(in.From, false); err != nil {
						return Result{}, err
					}
				}
				if in.Days == 0 {
					in.Days = defaultDays
				}
				r, err := d.Calendar.Range(ctx, from, from+int64(in.Days)*24*3600)
				if err != nil {
					return Result{}, err
				}
				out := make([]eventView, 0, len(r.Events))
				for _, e := range r.Events {
					if in.Calendar != "" && e.Calendar != in.Calendar {
						continue
					}
					out = append(out, d.eventView(e))
				}
				return jsonText(map[string]any{"events": out, "truncated": r.Truncated, "timeZone": d.zone().String()})
			},
		},
		{
			Name: "calendar_save", Scope: "calendar.write", Mutates: true,
			Description: "Add an event to the owner's Calendar, or change one: what you leave out stays, also people, reminders and all else in it. For an event that repeats, id from calendar_list changes every time and oneId only that one.",
			Schema: obj(map[string]prop{
				"id": str("An event to change: id or oneId from calendar_list", 64), "title": str("Title", 500), "start": str(when, 40),
				"end":      str("The same way; for an all-day event the day after its last one. By default an hour, or one day", 40),
				"allDay":   {"type": "boolean"},
				"location": str("Place", 500), "note": str("Note", 4000),
				"repeats": str("iCalendar rule, e.g. FREQ=WEEKLY;BYDAY=MO; empty for once", 300), "calendar": str("Which calendar; the owner's own by default", 100),
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[eventArgs](args)
				if err != nil {
					return Result{}, err
				}
				if _, only := c.Fixed["calendar"]; only && in.ID != "" {
					old, err := d.Calendar.Get(ctx, in.ID)
					if err != nil {
						return Result{}, err
					}
					if in.Calendar == nil || old.Calendar != *in.Calendar {
						return Result{}, calendar.ErrNotFound
					}
				}
				it, err := d.saveEvent(ctx, in)
				if err != nil {
					return Result{}, err
				}
				return jsonText(d.eventView(it))
			},
		},
		{
			Name: "calendar_delete", Scope: "calendar.write", Mutates: true,
			Description: "Delete a Calendar event. For one that repeats, id from calendar_list deletes every time and oneId only that one.",
			Schema:      obj(map[string]prop{"id": str("id or oneId from calendar_list", 64)}, "id"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID string `json:"id"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				it, err := d.Calendar.Get(ctx, in.ID)
				if err != nil {
					return Result{}, err
				}
				if it.Source == "device" {
					return Result{}, calendar.ErrInvalid
				}
				return Result{Text: `{"ok":true}`}, d.Calendar.Delete(ctx, in.ID)
			},
		},
	}
}

// reachable is the contact when the owner shares it with this caller.
func (d Deps) reachable(ctx context.Context, c Caller, id string) (contacts.ContactItem, error) {
	return d.Contacts.GetIn(ctx, d.Contacts.ScopeFor(ctx, c.Kind), id)
}

func (d Deps) auditContacts(ctx context.Context, c Caller, action, target string, n int) {
	if c.Kind != contacts.KindOwner {
		d.Contacts.Audit(ctx, c.Kind, c.ID, action, target, n)
	}
}

type contactArgs struct {
	ID string `json:"id"`
	contacts.ContactInput
}

func contactTools(d Deps) []Tool {
	values := func(desc string) prop {
		return array(desc, object("", map[string]prop{"label": str("home, work, mobile…", 40), "value": str("", 1000)}, "value"), 20)
	}
	return []Tool{
		{
			Name: "contacts_list", Scope: "contacts.read",
			Description: "Find the owner's contacts by name, organisation, phone, email or label, or list them by name. Only those the owner shares with API clients are here; with an id, one of them.",
			Schema: obj(map[string]prop{
				"id": str("One contact", 40), "query": str("What to look for", 100), "favorites": {"type": "boolean"},
				"cursor": str("next from the page before", 2800), "limit": integer("At most this many; default 50", 1, maxListed),
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID        string `json:"id"`
					Query     string `json:"query"`
					Favorites bool   `json:"favorites"`
					Cursor    string `json:"cursor"`
					Limit     int    `json:"limit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.ID != "" {
					it, err := d.reachable(ctx, c, in.ID)
					if err != nil {
						return Result{}, err
					}
					d.auditContacts(ctx, c, "read.get", it.ID, 1)
					return jsonText(it)
				}
				if in.Limit == 0 {
					in.Limit = maxListed
				}
				r, err := d.Contacts.ListIn(ctx, d.Contacts.ScopeFor(ctx, c.Kind), in.Query, in.Favorites, in.Cursor, in.Limit)
				if err != nil {
					return Result{}, err
				}
				d.auditContacts(ctx, c, "read.list", "", len(r.Items))
				return jsonText(r)
			},
		},
		{
			Name: "contacts_save", Scope: "contacts.write", Mutates: true,
			Description: "Add a contact, or change one the owner shares with you (id from contacts_list): what you leave out stays; a list you send replaces the old one.",
			Schema: obj(map[string]prop{
				"id": str("A contact to change", 40), "name": str("Full name", 1000), "given": str("", 1000), "family": str("", 1000),
				"org": str("Organisation", 1000), "title": str("Job title", 1000), "note": str("", 4000), "birthday": str("YYYY-MM-DD", 40),
				"phones": values("Phone numbers"), "emails": values("Email addresses"), "addresses": values("Postal addresses"),
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[contactArgs](args)
				if err != nil {
					return Result{}, err
				}
				if in.ID == "" {
					it, err := d.Contacts.Create(ctx, in.ContactInput)
					if err != nil {
						return Result{}, err
					}
					return jsonText(it)
				}
				old, err := d.reachable(ctx, c, in.ID)
				if err != nil {
					return Result{}, err
				}
				// Unmarshal into a filled list would mix an old label into a new value.
				if in.Phones != nil {
					old.Phones = nil
				}
				if in.Emails != nil {
					old.Emails = nil
				}
				if in.Addresses != nil {
					old.Addresses = nil
				}
				next := contactArgs{
					Name: old.Name, Given: old.Given, Family: old.Family, Org: old.Org, Title: old.Title, Note: old.Note, Birthday: old.Birthday,
					Phones: old.Phones, Emails: old.Emails, Addresses: old.Addresses, Labels: old.Labels, Favorite: old.Favorite,
				}
				if err := json.Unmarshal(args, &next); err != nil {
					return Result{}, ErrArgs
				}
				it, err := d.Contacts.Update(ctx, in.ID, contacts.ContactChange{ContactInput: next.ContactInput, ETag: old.ETag})
				if err != nil {
					return Result{}, err
				}
				return jsonText(it)
			},
		},
		{
			Name: "contacts_delete", Scope: "contacts.write", Mutates: true,
			Description: "Delete a contact the owner shares with you.",
			Schema:      obj(map[string]prop{"id": str("id from contacts_list", 40)}, "id"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID string `json:"id"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if _, err := d.reachable(ctx, c, in.ID); err != nil {
					return Result{}, err
				}
				return Result{Text: `{"ok":true}`}, d.Contacts.Delete(ctx, in.ID)
			},
		},
	}
}

type inboxView struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	From     string `json:"from"`
	App      string `json:"app,omitempty"`
	Title    string `json:"title,omitempty"`
	Body     string `json:"body,omitempty"`
	Status   string `json:"status"`
	At       string `json:"at"`
	Unread   bool   `json:"unread,omitempty"`
	NeedsYou bool   `json:"needsOwner,omitempty"`
	Withheld bool   `json:"withheld,omitempty"`
}

// inboxViewOf leaves out what answers an item (its nonce and options) and what was answered.
func inboxViewOf(it inbox.InboxItem, zone *time.Location) inboxView {
	v := inboxView{ID: it.ID, Kind: string(it.Kind), From: it.Sender, App: it.App(), Title: it.Title, Body: it.Body, Status: it.Status, At: time.Unix(it.CreatedAt, 0).In(zone).Format(time.RFC3339), Unread: it.Unread, NeedsYou: it.NeedsYou}
	if msgscan.Secretive(it.Title + "\n" + it.Body) {
		v.Title, v.Body, v.Withheld = "", "", true
		return v
	}
	if it.FromVisitors {
		v.Title, v.Body = "A notice of a page for visitors", fromVisitors(it.Title+"\n"+it.Body)
	}
	return v
}

func inboxTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "inbox_list", Scope: "inbox.read",
			Description: "List what is in the owner's Inbox, newest first: requests that wait for the owner, notes from agents and skills, and app notifications. Only the owner answers them. withheld means that the owner does not let agents read its words: an app's notification with a code or a link, a message about a call, an SMS or a mail, or a request to send a mail or an SMS." + untrustedNote,
			Schema: obj(map[string]prop{
				"filter": enum("all (default), needs: waits for the owner, app: from the phone's apps, agent: from agents and skills", "all", "needs", "app", "agent"),
				"cursor": str("next from the page before", 128),
				"limit":  integer("At most this many; default 20", 1, maxListed),
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Filter string `json:"filter"`
					Cursor string `json:"cursor"`
					Limit  int    `json:"limit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.Limit == 0 {
					in.Limit = 20
				}
				items, next, err := d.Inbox.List(ctx, inbox.Filter(in.Filter), in.Cursor, in.Limit)
				if err != nil {
					return Result{}, err
				}
				var kept []string
				if c.Kind != "owner" && d.KeptApps != nil {
					kept = d.KeptApps(ctx)
				}
				p := d.policy(ctx)
				out := make([]inboxView, 0, len(items))
				for _, it := range items {
					if c.Kind != "owner" {
						var ok bool
						if it, ok = it.ForAgents(p); !ok {
							continue
						}
						if it.Withheld {
							v := inboxViewOf(it, d.zone())
							v.Withheld = true
							out = append(out, v)
							continue
						}
					}
					if it.Of(kept) {
						continue
					}
					out = append(out, inboxViewOf(it, d.zone()))
				}
				return jsonText(struct {
					Items []inboxView `json:"items"`
					Next  string      `json:"next,omitempty"`
				}{out, next})
			},
		},
		{
			Name: "inbox_done", Scope: "inbox.write", Mutates: true,
			Description: "Mark an Inbox item as done. Not for one that waits for the owner.",
			Schema:      obj(map[string]prop{"id": str("id from inbox_list", 40)}, "id"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID string `json:"id"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				return Result{Text: `{"ok":true}`}, d.Inbox.MarkDone(ctx, in.ID)
			},
		},
	}
}
