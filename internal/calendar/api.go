package calendar

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/ical"
)

const tag = "Calendar"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid event or range")
	case errors.Is(err, ErrChanged):
		return huma.Error409Conflict("the event was changed meanwhile")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many events")
	case errors.Is(err, ical.ErrEmpty):
		return huma.Error422UnprocessableEntity("no events in the file")
	case errors.Is(err, ical.ErrTooLarge):
		return huma.Error422UnprocessableEntity("the file is over the import limits")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("phone sync is not available yet")
	case errors.Is(err, ErrNotOnDevice):
		return huma.Error422UnprocessableEntity("the event is not on the phone")
	case errors.Is(err, ErrAsleep):
		return huma.Error409Conflict("the phone is not running")
	case errors.Is(err, ErrOldPhone):
		return huma.Error409Conflict("the phone needs an update before Popcan can read its calendars")
	case errors.Is(err, ErrNoApp):
		return huma.Error501NotImplemented("the phone has no calendar app")
	case errors.Is(err, ErrOpenFailed):
		return huma.Error502BadGateway("the phone could not open the event")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type idIn struct {
	ID string `path:"id" maxLength:"64" doc:"eventId for every time of an event, id for this one"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("calendar-range", http.MethodGet, "/api/v1/calendar", "Events and expanded occurrences overlapping a window (at most 400 days)", "calendar.read"),
		func(ctx context.Context, in *struct {
			From int64 `query:"from" required:"true"`
			To   int64 `query:"to" required:"true"`
		},
		) (*struct{ Body CalendarRange }, error) {
			r, err := svc.Range(ctx, in.From, in.To)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CalendarRange }{Body: r}, nil
		})
	api.Register(s, op("calendar-sources", http.MethodGet, "/api/v1/calendar-sources", "Calendars with their event counts", "calendar.read"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				SyncAvailable bool             `json:"syncAvailable"`
				Sources       []CalendarSource `json:"sources"`
			}
		}, error,
		) {
			src, err := svc.Sources(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					SyncAvailable bool             `json:"syncAvailable"`
					Sources       []CalendarSource `json:"sources"`
				}
			}{}
			o.Body.SyncAvailable, o.Body.Sources = svc.phone() != nil, src
			return o, nil
		})
	owned := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}
	}
	api.Register(s, owned("calendar-phone", http.MethodGet, "/api/v1/calendar-phone", "The calendars of every account on the phone, which are left out, and why bookings offer no times"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body PhoneCalendars }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			v, err := svc.PhoneCalendars(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body PhoneCalendars }{Body: v}, nil
		})
	api.Register(s, owned("calendar-phone-set", http.MethodPut, "/api/v1/calendar-phone/{key}", "Leave a calendar of the phone out, or take it in again"),
		func(ctx context.Context, in *struct {
			Key  string `path:"key" pattern:"^[0-9a-f]{32}$"`
			Body struct {
				LeftOut bool `json:"leftOut"`
			}
		},
		) (*struct{ Body PhoneCalendars }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			v, err := svc.LeaveOut(ctx, in.Key, in.Body.LeftOut)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body PhoneCalendars }{Body: v}, nil
		})
	api.Register(s, op("calendar-get", http.MethodGet, "/api/v1/calendar/{id}", "Get an event or one time of it, with its reminders and people", "calendar.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body CalendarEventItem }, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CalendarEventItem }{Body: it}, nil
		})
	api.Register(s, op("calendar-create", http.MethodPost, "/api/v1/calendar", "Create an event", "calendar.write"),
		func(ctx context.Context, in *struct{ Body CalendarInput }) (*struct{ Body CalendarEventItem }, error) {
			it, err := svc.Create(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CalendarEventItem }{Body: it}, nil
		})
	api.Register(s, op("calendar-update", http.MethodPut, "/api/v1/calendar/{id}", "Change an event kept by Popcan or imported, or one time of it", "calendar.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body CalendarChange
		},
		) (*struct{ Body CalendarEventItem }, error) {
			it, err := svc.Update(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CalendarEventItem }{Body: it}, nil
		})
	api.Register(s, op("calendar-delete", http.MethodDelete, "/api/v1/calendar/{id}", "Delete an event with every time it repeats, or one time of it", "calendar.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	importOp := op("calendar-import", http.MethodPost, "/api/v1/calendar-import", "Import an iCalendar file", "calendar.write")
	importOp.MaxBodyBytes = 5 << 20
	api.Register(s, importOp,
		func(ctx context.Context, in *struct {
			Body struct {
				ICS      string `json:"ics" maxLength:"4194304"`
				Calendar string `json:"calendar,omitempty" maxLength:"100"`
			}
		},
		) (*struct{ Body CalendarImportResult }, error) {
			r, err := svc.Import(ctx, []byte(in.Body.ICS), in.Body.Calendar)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CalendarImportResult }{Body: r}, nil
		})
	api.Register(s, op("calendar-export", http.MethodGet, "/api/v1/calendar-export", "Download every event as an iCalendar file", "calendar.read"),
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			b, err := svc.Export(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "text/calendar; charset=utf-8")
				hc.SetHeader("Content-Length", strconv.Itoa(len(b)))
				hc.SetHeader("Content-Disposition", `attachment; filename="calendar.ics"`)
				_, _ = hc.BodyWriter().Write(b)
			}}, nil
		})
	api.Register(s, op("calendar-open", http.MethodPost, "/api/v1/calendar/{id}/open", "Open a phone event in the calendar app on display 0", "devices.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.OpenOnDevice(ctx, in.ID))
		})
	api.Register(s, op("calendar-sync", http.MethodPost, "/api/v1/calendar-sync", "Pull calendars from the phone now", "calendar.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body CalendarSyncResult }, error) {
			r, err := svc.SyncNow(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CalendarSyncResult }{Body: r}, nil
		})
}
