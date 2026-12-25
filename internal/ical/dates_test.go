package ical

import (
	"testing"
	"time"
)

func TestDatesLeftOutOfASeries(t *testing.T) {
	t.Parallel()
	nine := time.Date(2030, 6, 3, 9, 0, 0, 0, time.UTC)
	for text, want := range map[string][]time.Time{
		"":                                  nil,
		"20300603T090000Z":                  {nine},
		"20300603T090000":                   {nine},
		"20300603T090000Z,20300604T090000Z": {nine, nine.AddDate(0, 0, 1)},
		"Europe/Berlin;20300603T110000":     {nine},
		"TZID=Europe/Berlin;20300603T110000\n20300604T090000Z": {nine, nine.AddDate(0, 0, 1)},
		"20300603":                         {time.Date(2030, 6, 3, 0, 0, 0, 0, time.UTC)},
		"My/Office;20300603T110000":        nil,
		"nonsense,,20300603T090000Z,\n;\n": {nine},
	} {
		got := ParseDates(text, time.LoadLocation)
		same := len(got) == len(want)
		for i := range got {
			same = same && got[i].Equal(want[i])
		}
		if !same {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestWhenASeriesIsOver(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	for text, x := range map[string]struct {
		last time.Time
		ok   bool
	}{
		"FREQ=DAILY":                          {},
		"FREQ=DAILY;COUNT=3":                  {start.AddDate(0, 0, 2), true},
		"FREQ=WEEKLY;BYDAY=SA,SU;COUNT=3":     {start.AddDate(0, 0, 7), true},
		"FREQ=MONTHLY;COUNT=2":                {time.Date(2026, 3, 31, 9, 0, 0, 0, time.UTC), true},
		"FREQ=DAILY;COUNT=100000":             {},
		"FREQ=DAILY;UNTIL=20260301T000000Z":   {time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), true},
		"FREQ=YEARLY;INTERVAL=1000;COUNT=900": {start.AddDate(899000, 0, 0), true},
	} {
		r, err := ParseRule(text)
		if err != nil {
			t.Fatal(text, err)
		}
		end, ok := r.Ends(start, time.Hour)
		if ok != x.ok || ok && !end.Equal(x.last.Add(time.Hour)) {
			t.Errorf("%s: %v %v", text, end, ok)
		}
	}
}

func FuzzParseDates(f *testing.F) {
	f.Add("TZID=Europe/Berlin;20300603T110000,20300604\n20300604T090000Z")
	f.Fuzz(func(t *testing.T, text string) {
		if got := ParseDates(text, time.LoadLocation); len(got) > len(text)/8 {
			t.Fatal("more dates than the text holds")
		}
	})
}
