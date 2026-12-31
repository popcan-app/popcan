package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/settings"
)

// wireBookings lets skills and pages find and claim times in the calendar. The owner answers in the Inbox (DECISIONS 301).
func (a *App) wireBookings(now func() time.Time) {
	svc := bookings.New(bookings.Deps{
		Q: a.Store.Q, Store: a.Store, Calendar: a.Surfaces.Calendar, Desk: bookingDesk{a.Surfaces.Inbox}, Title: a.bookingTitle, Now: now,
		Origin: func(ctx context.Context) string { return strings.TrimSuffix(a.pagesOrigin(ctx), "/") },
		LinkAt: a.bookingOrigin,
	})
	a.Surfaces.Bookings = svc
	a.Surfaces.Inbox.OnResolved(bookings.Asker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error {
		return svc.Answer(ctx, r.Ref, r.Decision == inbox.AllowOnce)
	}))
}

// bookingOrigin is empty for a skill while pages open on the owner's computer only: whoever it writes to is elsewhere.
func (a *App) bookingOrigin(ctx context.Context, owner string) string {
	at := strings.TrimSuffix(a.pagesOrigin(ctx), "/")
	if _, page := pageOf(owner); !page && settings.OnThisComputer(api.NameOf(at)) {
		return ""
	}
	return at
}

func (a *App) bookingTitle(ctx context.Context, owner string) string {
	if page, ok := pageOf(owner); ok {
		title, err := a.Store.Q.PublishedTitle(ctx, page)
		if err != nil {
			return ""
		}
		return title
	}
	sk, err := a.Agents.Skills.Get(ctx, strings.TrimPrefix(owner, "skill:"))
	if err != nil {
		return ""
	}
	return sk.Meta.Name
}

// bookingPages reaches the bookings, which are wired after the port for pages.
type bookingPages struct{ a *App }

func (p bookingPages) Serve(w http.ResponseWriter, r *http.Request, key, rest string) (bool, error) {
	if p.a.Surfaces.Bookings == nil {
		return false, nil
	}
	return p.a.Surfaces.Bookings.Serve(w, r, key, rest)
}

// bookingDesk shows bookings in the Inbox. Titles are Popcan's words; a stranger's name and note are only in the body.
type bookingDesk struct{ in *inbox.Service }

func bookingWords(r bookings.Request) (sender, body string) {
	sender = "Bookings"
	if page, ok := pageOf(r.Owner); ok {
		sender = "Visitors of " + page
	}
	return sender, strings.TrimSpace(r.Title + "\n" + r.Name + "\n" + r.Note)
}

func (d bookingDesk) Ask(ctx context.Context, r bookings.Request) (string, error) {
	sender, body := bookingWords(r)
	title := "Confirm a booking: " + r.When
	if r.Unread {
		title = "The phone's calendars cannot be read, so this time may be taken. Book it anyway? " + r.When
	}
	facts := inbox.Facts{Effect: "Puts the booking in your calendar and confirms it to the visitor.", Calendar: "free"}
	if r.Unread {
		facts.Calendar, facts.Warning = "unread", inbox.WarnUnread
	}
	if note := strings.TrimSpace(r.Note); note != "" {
		facts.Quote = &inbox.InboxQuote{By: r.Name, Text: note}
	}
	t, err := d.in.RequestApproval(ctx, inbox.ApprovalRequest{Asker: bookings.Asker, Ref: r.ID, Sender: sender, SenderKey: r.Owner, Title: title, Body: body, TTL: r.TTL, Facts: facts})
	return t.ID, err
}

func (d bookingDesk) Withdraw(ctx context.Context, item string) {
	_ = d.in.TakeBack(ctx, item, "The booking was cancelled before you answered.")
}

func (d bookingDesk) Tell(ctx context.Context, r bookings.Request, title string) {
	sender, body := bookingWords(r)
	_, _ = d.in.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Source: "agent", Sender: sender, SenderKey: r.Owner, Title: title, Body: body, Push: inbox.PushMessage})
}
