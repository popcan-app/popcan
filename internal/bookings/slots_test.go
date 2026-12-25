package bookings

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
)

func options(t *testing.T, raw string) Options {
	t.Helper()
	o, err := ParseOptions([]byte(raw))
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return o
}

func unix(t *testing.T, s, zone string) int64 {
	t.Helper()
	z, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	d, err := time.ParseInLocation("2006-01-02 15:04", s, z)
	if err != nil {
		t.Fatal(err)
	}
	return d.Unix()
}

func TestOptionsAreChecked(t *testing.T) {
	t.Parallel()
	const good = `"zone":"Europe/Berlin","days":["mon"],"from":"09:00","to":"17:00","minutes":30`
	options(t, "{"+good+"}")
	for _, bad := range []string{
		``, `[]`, `{}`, `{` + good + `,"secret":1}`,
		`{"zone":"Local","days":["mon"],"from":"09:00","to":"17:00","minutes":30}`,
		`{"zone":"../../etc/passwd","days":["mon"],"from":"09:00","to":"17:00","minutes":30}`,
		`{"zone":"UTC","days":[],"from":"09:00","to":"17:00","minutes":30}`,
		`{"zone":"UTC","days":["monday"],"from":"09:00","to":"17:00","minutes":30}`,
		`{"zone":"UTC","days":["mon"],"from":"9:00","to":"17:00","minutes":30}`,
		`{"zone":"UTC","days":["mon"],"from":"17:00","to":"09:00","minutes":30}`,
		`{"zone":"UTC","days":["mon"],"from":"09:00","to":"25:00","minutes":30}`,
		`{"zone":"UTC","days":["mon"],"from":"09:00","to":"09:20","minutes":30}`,
		`{` + good + `,"gapMinutes":-1}`, `{` + good + `,"noticeHours":100000}`, `{` + good + `,"aheadDays":5000}`, `{` + good + `,"perDay":-1}`,
	} {
		if _, err := ParseOptions([]byte(bad)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestFreeTimesFollowTheClocksOfTheZone(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ options, now, zone, want string }{
		"the same hour before and after the clocks change": {
			`{"zone":"Europe/Berlin","days":["sat","mon"],"from":"14:00","to":"15:00","minutes":30,"aheadDays":3}`, "2027-03-27 08:00", "Europe/Berlin",
			"03-27 13:00,03-27 13:30,03-29 12:00,03-29 12:30",
		},
		"an hour the clocks skip": {
			`{"zone":"Europe/Berlin","days":["sun"],"from":"02:00","to":"04:00","minutes":30,"aheadDays":1}`, "2027-03-27 08:00", "Europe/Berlin",
			"03-28 01:00,03-28 01:30",
		},
		"a window that begins in it": {
			`{"zone":"Europe/Berlin","days":["sun"],"from":"02:30","to":"03:30","minutes":30,"aheadDays":1}`, "2027-03-27 08:00", "Europe/Berlin",
			"03-28 01:00",
		},
		"an hour that comes twice": {
			`{"zone":"Europe/Berlin","days":["sun"],"from":"02:00","to":"03:00","minutes":60,"aheadDays":1}`, "2027-10-30 08:00", "Europe/Berlin",
			"10-31 01:00",
		},
		"a midnight that is skipped": {
			`{"zone":"Africa/Cairo","days":["fri"],"from":"00:00","to":"02:00","minutes":30,"aheadDays":2}`, "2027-04-28 08:00", "Africa/Cairo",
			"04-29 22:00,04-29 22:30",
		},
		"up to midnight": {
			`{"zone":"Asia/Tokyo","days":["mon"],"from":"23:00","to":"24:00","minutes":30,"aheadDays":3}`, "2027-01-03 08:00", "Asia/Tokyo",
			"01-04 14:00,01-04 14:30",
		},
		"the day of the zone and not of UTC": {
			`{"zone":"Pacific/Auckland","days":["mon"],"from":"09:00","to":"10:00","minutes":60,"aheadDays":2}`, "2027-01-03 20:00", "Pacific/Auckland",
			"01-03 20:00",
		},
		"notice and gaps": {
			`{"zone":"UTC","days":["mon"],"from":"09:00","to":"12:00","minutes":30,"gapMinutes":10,"noticeHours":2,"aheadDays":1}`, "2027-01-04 07:30", "UTC",
			"01-04 09:40,01-04 10:20,01-04 11:00",
		},
	} {
		got, err := options(t, tt.options).Free(time.Unix(unix(t, tt.now, tt.zone), 0), nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range got {
			out = append(out, time.Unix(s, 0).UTC().Format("01-02 15:04"))
		}
		if strings.Join(out, ",") != tt.want {
			t.Errorf("%s: %v", name, out)
		}
	}
}

func TestWhatIsBusyIsNotFree(t *testing.T) {
	t.Parallel()
	const at = `{"zone":"America/New_York","days":["mon","tue"],"from":"09:00","to":"12:00","minutes":60,"aheadDays":1`
	now := time.Unix(unix(t, "2027-01-03 23:00", "America/New_York"), 0)
	day := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC).Unix()
	nine := unix(t, "2027-01-04 09:00", "America/New_York")
	for name, tt := range map[string]struct {
		options string
		busy    calendar.Busy
		want    int
	}{
		"nothing":                   {at + `}`, calendar.Busy{}, 3},
		"a meeting":                 {at + `}`, calendar.Busy{Start: nine + 1800, End: nine + 3600}, 2},
		"one that ends as it opens": {at + `}`, calendar.Busy{Start: nine - 3600, End: nine}, 3},
		"the same with a gap":       {at + `,"gapMinutes":30}`, calendar.Busy{Start: nine - 3600, End: nine}, 1},
		"a whole day of the zone":   {at + `}`, calendar.Busy{Start: day, End: day + 86400, AllDay: true}, 0},
		"the day before":            {at + `}`, calendar.Busy{Start: day - 86400, End: day, AllDay: true}, 3},
		"a birthday":                {at + `,"allDayFree":true}`, calendar.Busy{Start: day, End: day + 86400, AllDay: true}, 3},
	} {
		got, err := options(t, tt.options).Free(now, []calendar.Busy{tt.busy})
		if err != nil || len(got) != tt.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func FuzzParseOptions(f *testing.F) {
	f.Add([]byte(`{"zone":"Europe/Berlin","days":["tue","thu"],"from":"14:00","to":"18:00","minutes":30,"gapMinutes":10,"noticeHours":12,"aheadDays":21,"perDay":4,"confirm":true}`), int64(1_800_000_000))
	f.Add([]byte(`{"zone":"Africa/Cairo","days":["fri"],"from":"00:00","to":"24:00","minutes":5,"aheadDays":180}`), int64(1_808_000_000))
	f.Fuzz(func(t *testing.T, raw []byte, now int64) {
		o, err := ParseOptions(raw)
		if err != nil || now < 0 || now > 7_000_000_000 {
			return
		}
		free, err := o.Free(time.Unix(now, 0), []calendar.Busy{{Start: now, End: now + 3600}})
		if err != nil || len(free) > MaxFree {
			t.Fatal(len(free), err)
		}
		p, _ := o.plan(time.LoadLocation)
		last := now
		for _, s := range free {
			if at := clock(time.Unix(s, 0).In(p.zone)); s <= last && last != now || s <= now || at < p.first || at >= p.end {
				b, _ := json.Marshal(o)
				t.Fatalf("%d after %d with %s", s, last, b)
			}
			last = s
		}
	})
}
