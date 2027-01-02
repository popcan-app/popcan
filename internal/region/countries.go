package region

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

// Order of day, month and year.
type Order string

const (
	DMY Order = "DMY"
	MDY Order = "MDY"
	YMD Order = "YMD"
)

// Day is the first one of a week.
type Day string

const (
	Monday   Day = "mon"
	Sunday   Day = "sun"
	Saturday Day = "sat"
	Friday   Day = "fri"
)

type Clock string

const (
	Hours24 Clock = "24"
	Hours12 Clock = "12"
)

// Habits follow from a country. Shown is how dates are written there, Papers how a date with two readings in a paper is taken.
type Habits struct {
	Shown  Order
	Papers Order
	Week   Day
	Clock  Clock
}

//go:embed tables.json
var shipped []byte

type tables struct {
	habits map[string]Habits
	zones  map[string]string
}

var shippedTables = sync.OnceValue(func() tables {
	var f struct {
		Countries  string            `json:"countries"`
		Week       map[Day]string    `json:"week"`
		Twelve     string            `json:"twelve"`
		Order      map[Order]string  `json:"order"`
		MonthFirst string            `json:"monthFirst"`
		Zones      map[string]string `json:"zones"`
	}
	_ = json.Unmarshal(shipped, &f)
	t := tables{habits: map[string]Habits{}, zones: map[string]string{}}
	for c := range strings.FieldsSeq(f.Countries) {
		t.habits[c] = Habits{Shown: DMY, Papers: DMY, Week: Monday, Clock: Hours24}
	}
	change := func(countries string, f func(*Habits)) {
		for c := range strings.FieldsSeq(countries) {
			h := t.habits[c]
			f(&h)
			t.habits[c] = h
		}
	}
	for day, cs := range f.Week {
		change(cs, func(h *Habits) { h.Week = day })
	}
	for order, cs := range f.Order {
		change(cs, func(h *Habits) { h.Shown = order })
	}
	change(f.Twelve, func(h *Habits) { h.Clock = Hours12 })
	change(f.MonthFirst, func(h *Habits) { h.Papers = MDY })
	change(yearFirstPapers, func(h *Habits) { h.Papers = YMD })
	for c, zs := range f.Zones {
		for z := range strings.FieldsSeq(zs) {
			t.zones[z] = c
		}
	}
	return t
})

// Elsewhere a short year at the front is too rare: 20/01/26 would become 2020.
const yearFirstPapers = "CN HU JP KR TW"

// CheckCountry fits the definition of the setting: two capital letters of a country, or nothing.
func CheckCountry(value string) error {
	if _, ok := shippedTables().habits[value]; !ok && value != "" {
		return ErrInvalid
	}
	return nil
}

// HabitsOf says nothing without a country: then nothing is filled in.
func HabitsOf(country string) (Habits, bool) {
	h, ok := shippedTables().habits[country]
	return h, ok
}

// Country is that of the time zone. Without one it is that of the browser's first language, since many a browser is in en-US far from
// there.
func Country(zone string, browser []string) string {
	if c, ok := shippedTables().zones[zone]; ok {
		return c
	}
	if len(browser) == 0 {
		return ""
	}
	c, _ := parse(strings.TrimSpace(browser[0]))
	if CheckCountry(c.country) != nil {
		return ""
	}
	return c.country
}

// Proposal fills in the first setup. Habits are empty without a country, and then those settings stay as they are.
type Proposal struct {
	Languages []string
	Country   string
	Habits    Habits
}

func Propose(zone string, browser []string) Proposal {
	p := Proposal{Languages: Clean(browser), Country: Country(zone, browser)}
	if len(p.Languages) == 0 {
		p.Languages = []string{English}
	}
	p.Habits, _ = HabitsOf(p.Country)
	return p
}
