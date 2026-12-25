package devicesync

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestMovedCancelledAndFreeOccurrencesOfThePhone(t *testing.T) {
	svc, _, fl := setup(t)
	const (
		week   = 7 * 24 * 3600 * 1000
		weekly = `"title":"Stand-up","start":1796716800000,"rrule":"FREQ=WEEKLY;COUNT=5","duration":"PT1H","timezone":"UTC"`
	)
	start := time.UnixMilli(first).UTC()
	fifth := start.AddDate(0, 0, 28)
	phoneOf(fl.set(t, deviceapi.FeatureCalendarAccounts), func() []cal {
		return []cal{
			{id: 1, account: "a", kind: "LOCAL", name: "Work", rows: []row{
				{10, `"title":"Moved","start":` + itoa(first+week+7200000) + `,"end":` + itoa(first+week+10800000) + `,"originalId":12,"originalStart":` + itoa(first+week)},
				{12, weekly + `,"exdate":"` + fifth.Format("20060102T150405Z") + `"`},
				{13, `"title":"Gone","start":` + itoa(first+2*week) + `,"end":` + itoa(first+2*week+3600000) + `,"status":"cancelled","originalId":12,"originalStart":` + itoa(first+2*week)},
				{14, `"title":"Lunch","start":` + itoa(first+7200000) + `,"end":` + itoa(first+10800000) + `,"free":true`},
			}},
			{id: 2, account: "b", kind: "LOCAL", name: "Other", rows: []row{
				{20, `"title":"Not its own","start":` + itoa(first+90*24*3600000) + `,"end":` + itoa(first+90*24*3600000+3600000) + `,"originalId":12,"originalStart":` + itoa(first)},
			}},
		}
	})
	if err := svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := svc.Range(t.Context(), start.Unix(), start.AddDate(0, 0, 40).Unix())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]calendar.CalendarEventItem{}
	for _, e := range r.Events {
		got[e.Title] = append(got[e.Title], e)
	}
	if s := got["Stand-up"]; len(s) != 2 || s[0].Start != start.Unix() || s[1].Start != start.AddDate(0, 0, 21).Unix() {
		t.Errorf("%+v", s)
	}
	if len(got["Moved"]) != 1 || len(got["Gone"]) != 0 || len(got["Lunch"]) != 1 || !got["Lunch"][0].Free {
		t.Errorf("%+v", got)
	}
}
