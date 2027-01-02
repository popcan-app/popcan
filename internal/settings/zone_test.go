package settings

import (
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/popcan-app/popcan/internal/region"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheZoneOfTheComputerHasAName(t *testing.T) {
	for _, tt := range []struct {
		tz   string
		set  bool
		link string
		want string
	}{
		{"", false, "/var/db/timezone/zoneinfo/Europe/Vilnius", "Europe/Vilnius"},
		{"", false, "../usr/share/zoneinfo/Asia/Tokyo", "Asia/Tokyo"},
		{"", false, "/etc/zoneinfo/UTC", "UTC"},
		{"", false, "/somewhere/else", "UTC"},
		{"", false, "", "UTC"},
		{"", true, "/usr/share/zoneinfo/Asia/Tokyo", "UTC"},
		{"Europe/Berlin", true, "/usr/share/zoneinfo/Asia/Tokyo", "Europe/Berlin"},
		{":Europe/Berlin", true, "", "Europe/Berlin"},
		{"/usr/share/zoneinfo/Europe/Berlin", true, "", "Europe/Berlin"},
		{"EET-2EEST", true, "", "UTC"},
		{"Local", true, "", "UTC"},
		{"../../etc/passwd", true, "", "UTC"},
	} {
		if got := nameOfZone(tt.tz, tt.set, tt.link); got != tt.want {
			t.Errorf("%+v: %q", tt, got)
		}
	}
}

func TestOneAnswerForTheTimeZone(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, time.Now, Builtin)
	s.OnHost("Asia/Tokyo")
	for value, want := range map[string]string{"": "Asia/Tokyo", "Europe/Vilnius": "Europe/Vilnius"} {
		if err := s.Set(ctx, "server.timeZone", value); err != nil {
			t.Fatal(err)
		}
		if s.Zone(ctx) != want || s.Location(ctx).String() != want {
			t.Errorf("%q: %s for the apps, %s for Popcan", value, s.Zone(ctx), s.Location(ctx))
		}
	}
}

func TestWhatACountryProposesCanBeSaved(t *testing.T) {
	def := func(key string) Def {
		return Builtin[slices.IndexFunc(Builtin, func(d Def) bool { return d.Key == key })]
	}
	week, clock, country := def("panel.weekStart"), def("panel.timeFormat"), def("region.country")
	for _, c := range []string{"LT", "US", "EG", "MV"} {
		h, ok := region.HabitsOf(c)
		if !ok || week.Validate(string(h.Week)) != nil || clock.Validate(string(h.Clock)) != nil || country.Validate(c) != nil {
			t.Errorf("%s: %+v", c, h)
		}
	}
}
