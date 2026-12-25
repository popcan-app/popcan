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
	far, err := time.LoadLocation("Pacific/Honolulu")
	if err != nil {
		t.Fatal(err)
	}
	const day = 24 * time.Hour
	for text, x := range map[string]struct {
		day   int
		slack time.Duration
		ok    bool
	}{
		"FREQ=DAILY":                                             {day: 5},
		"FREQ=DAILY;COUNT=3":                                     {5, 4 * day, true},
		"FREQ=DAILY;UNTIL=20260301":                              {5, 4 * day, true},
		"FREQ=DAILY;UNTIL=20260301T000000Z":                      {5, 4 * day, true},
		"FREQ=WEEKLY;COUNT=1":                                    {5, 16 * day, true},
		"FREQ=WEEKLY;BYDAY=SA,SU;COUNT=3":                        {5, 16 * day, true},
		"FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,TU,WE,TH,FR;COUNT=1500": {8, 30 * day, true},
		"FREQ=MONTHLY;COUNT=2":                                   {28, 64 * day, true},
		"FREQ=MONTHLY;BYDAY=1MO;COUNT=10":                        {20, 64 * day, true},
		"FREQ=MONTHLY;BYDAY=-1FR;COUNT=10":                       {31, 64 * day, true},
		"FREQ=MONTHLY;BYMONTHDAY=-1;COUNT=10":                    {31, 64 * day, true},
		"FREQ=YEARLY;COUNT=4":                                    {5, 800 * day, true},
		"FREQ=YEARLY;BYMONTH=1;BYDAY=1MO;COUNT=4":                {20, 800 * day, true},
		"FREQ=MONTHLY;BYMONTHDAY=31;COUNT=2":                     {day: 5},
		"FREQ=MONTHLY;INTERVAL=1;COUNT=2":                        {day: 31},
		"FREQ=MONTHLY;BYDAY=5MO;COUNT=2":                         {day: 5},
	} {
		r, err := ParseRule(text)
		if err != nil {
			t.Fatal(text, err)
		}
		start := time.Date(2026, 1, x.day, 23, 0, 0, 0, far)
		end, ok := r.Ends(start, time.Hour)
		if ok != x.ok {
			t.Errorf("%s: %v %v", text, end, ok)
		}
		if !ok {
			continue
		}
		all := r.Occurrences(start, start, start.AddDate(50, 0, 0), time.Hour, 5000)
		if last := all[len(all)-1].Add(time.Hour); end.Before(last) || end.Sub(last) > x.slack {
			t.Errorf("%s: %v, the last one is over at %v", text, end, last)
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
