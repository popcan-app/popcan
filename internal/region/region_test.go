package region

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestFind(t *testing.T) {
	for _, tt := range []struct {
		tag     string
		accepts string
		want    string
	}{
		{"pt-BR", "de pt_BR pt_PT", "pt_BR"},
		{"PT_br", "pt-BR", "pt-BR"},
		{"pt-BR", "pt-PT", ""},
		{"pt-PT", "pt-BR", ""},
		{"pt-AO", "pt-BR pt-PT", "pt-PT"},
		{"pt-BR", "pt-PT pt", "pt"},
		{"pt", "pt-BR pt-PT", "pt-BR"},
		{"zh-TW", "zh-Hans zh-Hant", "zh-Hant"},
		{"zh-HK", "zh-Hans zh-Hant", "zh-Hant"},
		{"zh-HK", "zh-CN zh-TW", "zh-TW"},
		{"zh-HK", "zh_CN zh_TW zh_HK", "zh_HK"},
		{"zh-Hant-HK", "zh_TW zh_HK", "zh_HK"},
		{"zh-TW", "zh zh-CN", ""},
		{"zh-CN", "zh-TW zh", "zh"},
		{"zh-SG", "zh-Hant zh-Hans", "zh-Hans"},
		{"yue", "zh-Hans zh-Hant", "zh-Hant"},
		{"de-AT", "de-DE de", "de"},
		{"de-AT", "de-DE", "de-DE"},
		{"lt", "en-US lt-LT", "lt-LT"},
		{"lt-LT", "en lt_LT", "lt_LT"},
		{"lt-LT", "de en fr", ""},
		{"es-MX", "es-ES es-AR", "es-ES"},
		{"en-LT", "en en-US", "en"},
		{"en-US", "en en-US", "en-US"},
		{"en", "en-GB en", "en"},
		{"nb-NO", "nn no", "no"},
		{"nb-NO", "no nb", "nb"},
		{"nn-NO", "nb", ""},
		{"nn-NO", "nb no", "no"},
		{"no", "nb_NO", "nb_NO"},
		{"he-IL", "iw", "iw"},
		{"id-ID", "in", "in"},
		{"tl", "fil", "fil"},
		{"sr-RS", "sr-Latn sr", "sr"},
		{"sr-Latn-RS", "sr", ""},
		{"cmn-Hans-CN", "zh-Hant zh-Hans", "zh-Hans"},
		{"cmn-TW", "zh-Hans zh-Hant", "zh-Hant"},
		{"cmn-Hant", "zh-Hans zh-Hant", "zh-Hant"},
		{"cmn", "zh-Hant zh", "zh"},
		{"arb-EG", "ar", "ar"},
		{"mul", "mul en", ""},
		{"", "en", ""},
		{"*", "en", ""},
		{"xx", "xx en", ""},
		{"und", "en", ""},
		{"en\n", "en", ""},
		{"en", "", ""},
		{"en", "not-a-culture! en", "en"},
	} {
		got, ok := Find(tt.tag, strings.Fields(tt.accepts))
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("%q in %q is %q, want %q", tt.tag, tt.accepts, got, tt.want)
		}
	}
}

func TestFindAll(t *testing.T) {
	accepts := []string{"de", "en", "lt", "ru", "zh-Hans"}
	for _, tt := range []struct{ tags, want []string }{
		{[]string{"ru-RU", "lt-LT", "en-US"}, []string{"ru", "lt", "en"}},
		{[]string{"en-US", "en-GB", "fr-FR", "de-AT"}, []string{"en", "de"}},
		{[]string{"zh-TW"}, []string{"en"}},
		{nil, []string{"en"}},
	} {
		if got := FindAll(tt.tags, accepts); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%v: %v", tt.tags, got)
		}
	}
	if got := FindAll([]string{"fr"}, []string{"de"}); len(got) != 0 {
		t.Errorf("%v is no language of the app", got)
	}
}

func TestLanguagesOfTheSetting(t *testing.T) {
	for value, ok := range map[string]bool{
		"mul": false, "zxx": false, "cmn-CN": false, "": true, "ru-RU,lt-LT,en-US": true, "en": true, "zh-TW": true, "zh-Hans-TW": true, "sr-Latn": true, "es-419": true,
		"ru-RU,ru-RU": false, "ru_RU": false, "ru-ru": false, "ru, lt": false, "ru,": false, ",": false, "xx": false, "*": false, "iw": false,
		"zh-Hant-TW": false, "en-US-u-hc-h12": false, "not a culture!": false, "en\n": false, "../en": false,
		"ru,lt,en,de,fr,es,it,pl,uk,lv":    true,
		"ru,lt,en,de,fr,es,it,pl,uk,lv,et": false,
	} {
		if (CheckLanguages(value) == nil) != ok {
			t.Errorf("%q: %v", value, !ok)
		}
	}
	if got := Languages("lt-LT,en"); !slices.Equal(got, []string{"lt-LT", "en"}) {
		t.Error(got)
	}
	for _, v := range []string{"", "broken value"} {
		if got := Languages(v); !slices.Equal(got, []string{"en"}) {
			t.Errorf("%q: %v", v, got)
		}
	}
}

func TestClean(t *testing.T) {
	for _, tt := range []struct{ browser, want string }{
		{"ru-RU ru en-US en", "ru-RU en-US"},
		{"ru ru-RU en", "ru-RU en"},
		{"en-US en-GB", "en-US en-GB"},
		{"iw zh-Hant-TW ru-Cyrl-RU en-US-u-hc-h12", "he zh-TW ru-RU en-US"},
		{"zh-CN zh-TW", "zh-CN zh-TW"},
		{"pt pt-BR pt-PT", "pt-BR pt-PT"},
		{"* xx ?? lt", "lt"},
		{"ru lt en de fr es it pl uk lv et", "ru lt en de fr es it pl uk lv"},
		{"", ""},
	} {
		got := Clean(strings.Fields(tt.browser))
		if strings.Join(got, " ") != tt.want {
			t.Errorf("%q: %v", tt.browser, got)
		}
		if CheckLanguages(strings.Join(got, ",")) != nil {
			t.Errorf("%v cannot be saved", got)
		}
	}
}

func TestIn(t *testing.T) {
	for _, tt := range []struct{ tag, country, want string }{
		{"en-US", "LT", "en-LT"},
		{"ru", "RU", "ru-RU"},
		{"lt-LT", "", "lt-LT"},
		{"lt-LT", "xx", "lt-LT"},
		{"zh-TW", "LT", "zh-Hant-LT"},
		{"zh-CN", "TW", "zh-Hans-TW"},
		{"pt-BR", "LT", "pt-BR"},
		{"pt-PT", "BR", "pt-PT"},
		{"pt-PT", "LT", "pt-LT"},
		{"pt", "BR", "pt-BR"},
		{"?", "LT", ""},
	} {
		if got := In(tt.tag, tt.country); got != tt.want {
			t.Errorf("%s in %s is %q, want %q", tt.tag, tt.country, got, tt.want)
		}
	}
	if got, _ := Find(In("en-US", "LT"), []string{"en_US", "en_GB", "en"}); got != "en" {
		t.Error(got)
	}
}

func TestPropose(t *testing.T) {
	for _, tt := range []struct {
		zone    string
		browser []string
		want    Proposal
	}{
		{"Europe/Vilnius", []string{"en-US", "en"}, Proposal{[]string{"en-US"}, "LT", Habits{YMD, DMY, Monday, Hours24}}},
		{"America/New_York", []string{"en-US"}, Proposal{[]string{"en-US"}, "US", Habits{MDY, MDY, Sunday, Hours12}}},
		{"Etc/UTC", []string{"en"}, Proposal{[]string{"en"}, "", Habits{}}},
		{"", nil, Proposal{[]string{"en"}, "", Habits{}}},
		{"UTC", []string{"lt-LT", "en-US"}, Proposal{[]string{"lt-LT", "en-US"}, "LT", Habits{YMD, DMY, Monday, Hours24}}},
		{"UTC", []string{"lt", "en-US"}, Proposal{[]string{"lt", "en-US"}, "", Habits{}}},
		{"UTC", []string{"es-419"}, Proposal{[]string{"es-419"}, "", Habits{}}},
	} {
		if got := Propose(tt.zone, tt.browser); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s with %v: %+v", tt.zone, tt.browser, got)
		}
	}
}

func TestCountryOfAZone(t *testing.T) {
	for zone, want := range map[string]string{
		"Europe/Kiev": "UA", "Europe/Kyiv": "UA", "Asia/Calcutta": "IN", "Asia/Kolkata": "IN", "US/Pacific": "US", "Japan": "JP", "GB": "GB",
		"Africa/Timbuktu": "ML", "Europe/Oslo": "NO", "America/Toronto": "CA",
		"Etc/GMT-2": "", "GMT": "", "CET": "", "EST": "", "EST5EDT": "", "Local": "", "Europe/Nowhere": "", "europe/vilnius": "",
	} {
		if got := Country(zone, nil); got != want {
			t.Errorf("%s is in %q, want %q", zone, got, want)
		}
	}
}

func TestHabits(t *testing.T) {
	for country, want := range map[string]Habits{
		"GB": {DMY, DMY, Monday, Hours24},
		"CA": {YMD, DMY, Sunday, Hours12},
		"HU": {YMD, YMD, Monday, Hours24},
		"JP": {YMD, YMD, Sunday, Hours24},
		"ZA": {YMD, DMY, Sunday, Hours24},
		"ER": {MDY, DMY, Monday, Hours12},
		"EG": {DMY, DMY, Saturday, Hours12},
		"PH": {MDY, MDY, Sunday, Hours12},
		"AS": {MDY, MDY, Sunday, Hours12},
		"WS": {DMY, DMY, Sunday, Hours12},
	} {
		if got, ok := HabitsOf(country); !ok || got != want {
			t.Errorf("%s: %+v", country, got)
		}
	}
	for _, c := range []string{"", "XX", "lt", "001", "UK"} {
		if _, ok := HabitsOf(c); ok {
			t.Errorf("%q is a country", c)
		}
		if (CheckCountry(c) == nil) != (c == "") {
			t.Errorf("%q passes the check", c)
		}
	}
}

func TestTheTablesAreWhole(t *testing.T) {
	l := shippedTables()
	if len(l.habits) < 249 || len(l.zones) < 500 {
		t.Fatalf("%d countries, %d zones", len(l.habits), len(l.zones))
	}
	for c, h := range l.habits {
		if p, ok := parse("en-" + c); !ok || p.country != c {
			t.Errorf("%s is no country", c)
		}
		if !slices.Contains([]Order{DMY, MDY, YMD}, h.Shown) || !slices.Contains([]Order{DMY, MDY, YMD}, h.Papers) ||
			!slices.Contains([]Day{Monday, Sunday, Saturday, Friday}, h.Week) || !slices.Contains([]Clock{Hours24, Hours12}, h.Clock) {
			t.Errorf("%s: %+v", c, h)
		}
	}
	for z, c := range l.zones {
		if _, ok := l.habits[c]; !ok {
			t.Errorf("%s is in %q", z, c)
		}
		if strings.HasPrefix(z, "Etc/") {
			t.Errorf("%s is in no country", z)
		}
	}
	for _, z := range []string{"Europe/Vilnius", "America/New_York", "Asia/Kolkata"} {
		if _, err := time.LoadLocation(z); err != nil || l.zones[z] == "" {
			t.Errorf("%s: %v", z, err)
		}
	}
}

func FuzzFind(f *testing.F) {
	for _, s := range []string{"ru-RU", "zh_Hant_TW", "pt-BR", "no", "x-foo", "en-US-u-hc-h12", "\x00"} {
		f.Add(s, "en_US,zh,pt,nb")
	}
	f.Fuzz(func(t *testing.T, tag, list string) {
		accepts := strings.Split(list, ",")
		if got, ok := Find(tag, accepts); ok != (got != "") || ok && !slices.Contains(accepts, got) {
			t.Fatal("a code came out that the app does not have")
		}
		if v := strings.Join(Clean(append(accepts, tag)), ","); CheckLanguages(v) != nil {
			t.Fatalf("%q cannot be saved", v)
		}
	})
}
