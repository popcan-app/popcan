package bookings

import (
	"testing"
	"time"
)

func TestHoursNameThePlaceAndTheNextDay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		zone    string
		minutes int
		want    string
	}{
		{"Europe/Berlin", 30, "23:40 to Wednesday, 9 December, 00:10, Berlin time"},
		{"Europe/Berlin", 10, "23:40 to 23:50, Berlin time"},
		{"America/Argentina/Buenos_Aires", 10, "23:40 to 23:50, Buenos Aires time"},
		{"UTC", 10, "23:40 to 23:50, UTC"},
		{"Etc/GMT+3", 10, "23:40 to 23:50, Etc/GMT+3"},
	} {
		z, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, 12, 8, 23, 40, 0, 0, z)
		if got := hours(start, start.Add(time.Duration(c.minutes)*time.Minute), z); got != c.want {
			t.Errorf("%q instead of %q", got, c.want)
		}
	}
}
