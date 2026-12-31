package ical

import (
	"testing"
	"time"
)

// Parse is every event of a file by itself.
func Parse(data []byte, zones Zones) (Calendar, error) {
	f, err := Read(data, zones, 1<<30)
	if err != nil {
		return Calendar{}, err
	}
	cal := Calendar{Name: f.Name}
	for _, o := range f.Objects {
		s, err := o.Series()
		if err != nil {
			return Calendar{}, err
		}
		cal.Events = append(cal.Events, s.Event)
	}
	return cal, nil
}

func when(t *testing.T, s, zone string) time.Time {
	t.Helper()
	z, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", s, z)
	if err != nil {
		t.Fatal(err)
	}
	return at.UTC()
}
