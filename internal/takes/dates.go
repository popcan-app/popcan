package takes

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	nearDays = 60
	maxWeeks = 52
)

// seasons are how many days lie between the run and the day of the year of a date far away: a birthday soon stays one soon.
var seasons = []int{0, 7, 31, 62, 183, 304, 365}

var monthNames = []string{
	"january february march april may june july august september october november december",
	"jan feb mar apr may jun jul aug sep oct nov dec",
	"januar februar märz april mai juni juli august september oktober november dezember",
	"jan feb mär apr mai jun jul aug sep okt nov dez",
	"janvier février mars avril mai juin juillet août septembre octobre novembre décembre",
	"enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre",
	"gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre",
	"januari februari maart april mei juni juli augustus september oktober november december",
	"janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro",
	"stycznia lutego marca kwietnia maja czerwca lipca sierpnia września października listopada grudnia",
	"января февраля марта апреля мая июня июля августа сентября октября ноября декабря",
	"янв фев мар апр мая июн июл авг сен окт ноя дек",
	"січня лютого березня квітня травня червня липня серпня вересня жовтня листопада грудня",
	"sausio vasario kovo balandžio gegužės birželio liepos rugpjūčio rugsėjo spalio lapkričio gruodžio",
}

type monthName struct {
	n    int
	list []string
}

var (
	months = func() map[string]monthName {
		out := map[string]monthName{}
		for _, l := range monthNames {
			list := strings.Fields(l)
			for i, m := range list {
				if _, ok := out[m]; !ok {
					out[m] = monthName{i + 1, list}
				}
			}
		}
		out["sept"] = monthName{9, strings.Fields(monthNames[1])}
		return out
	}()

	monthAny = func() string {
		names := make([]string, 0, len(months))
		for m := range months {
			names = append(names, m)
		}
		slices.SortFunc(names, func(a, b string) int {
			if len(a) != len(b) {
				return len(b) - len(a)
			}
			return strings.Compare(a, b)
		})
		return "(" + strings.Join(names, "|") + ")"
	}()

	isoDate    = regexp.MustCompile(`(\d{4})([-/.])(\d{1,2})([-/.])(\d{1,2})`)
	tightTime  = regexp.MustCompile(`(\d{4})(\d{2})(\d{2})(T\d{4}(?:\d{2})?)`)
	tightDate  = regexp.MustCompile(`((?:19|20)\d{2})(\d{2})(\d{2})`)
	dayFirst   = regexp.MustCompile(`(\d{1,2})([-/.])(\d{1,2})([-/.])(\d{4}|\d{2})`)
	dayDotDate = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.`)
	dayMonth   = regexp.MustCompile(`(?i)(\d{1,2})(st|nd|rd|th|\.)?([ \x{a0}-]+(?:de |of )?)` + monthAny + `(\.?,?)(?:([ \x{a0}-]+(?:de )?)(\d{4}))?`)
	monthDay   = regexp.MustCompile(`(?i)` + monthAny + `(\.?[ \x{a0}]+)(\d{1,2})(st|nd|rd|th)?(?:(,? +)(\d{4}))?`)
	monthYear  = regexp.MustCompile(`(?i)` + monthAny + `(\.?[ \x{a0}]+(?:de )?)(\d{4})`)
	clockTime  = regexp.MustCompile(`([Tt]?\d{1,2}:\d{2}(?::\d{2})?)([.,]\d+)?Z?`)
	timeKey    = regexp.MustCompile(`(?:[a-z]At|_at|^at|(?i:time|date|stamp|ts|since|until|created|updated|expires|expiry|exp|iat|birth\w*))$`)
)

type day struct {
	y, m, d int
}

func (d day) time() time.Time { return time.Date(d.y, time.Month(d.m), d.d, 0, 0, 0, 0, time.UTC) }

func dayOf(t time.Time) day {
	y, m, d := t.Date()
	return day{y, int(m), d}
}

func (d day) valid() bool {
	return d.y >= 1900 && d.y < 2200 && dayOf(d.time()) == d
}

// moves are the stand-ins of dates: near the run all by the same days, others each by its own.
type moves struct {
	run        time.Time
	days       int
	far        map[day]day
	monthFirst bool
	rand       *rand.Rand
	seen       map[day]bool
	only       bool  // a day that was not seen before stays
	weeks      []int // days all near dates may move by
}

func newMoves(r *rand.Rand) *moves {
	days := 7 * (1 + r.IntN(4))
	if r.IntN(2) == 0 {
		days = -days
	}
	return &moves{days: days, far: map[day]day{}, rand: r, seen: map[day]bool{}}
}

// weigh keeps the moves by whole weeks after which most days are as many months from the run as before.
func (m *moves) weigh(seen map[day]bool) {
	months := func(a, b time.Time) int { return 12*(a.Year()-b.Year()) + int(a.Month()) - int(b.Month()) }
	best := -1
	for w := -maxWeeks; w <= maxWeeks; w++ {
		if w == 0 {
			continue
		}
		n := 0
		for d := range seen {
			if t := d.time(); m.near(t) && months(t, m.run) == months(t.AddDate(0, 0, 7*w), m.run.AddDate(0, 0, 7*w)) {
				n++
			}
		}
		if n > best {
			best, m.weeks = n, nil
		}
		if n == best {
			m.weeks = append(m.weeks, 7*w)
		}
	}
}

func (m *moves) near(t time.Time) bool {
	if m.run.IsZero() {
		return false
	}
	d := t.Sub(m.run)
	return d > -nearDays*24*time.Hour && d < nearDays*24*time.Hour
}

func (m *moves) move(d day) day {
	t := d.time()
	if m.only && !m.seen[d] {
		return d
	}
	m.seen[d] = true
	if m.near(t) {
		return dayOf(t.AddDate(0, 0, m.days))
	}
	if to, ok := m.far[d]; ok {
		return to
	}
	if to, ok := m.anniversary(d); ok {
		m.far[d] = to
		return to
	}
	by := 20 + m.rand.IntN(300)
	if t.Before(m.run) || m.run.IsZero() {
		by = -by
	}
	to := dayOf(t.AddDate(0, 0, by))
	m.far[d] = to
	return to
}

// anniversary gives a date far from the run another day and, when it is years away, another year.
func (m *moves) anniversary(d day) (day, bool) {
	if m.run.IsZero() {
		return day{}, false
	}
	next := day{m.run.Year(), d.m, d.d}
	if next.time().Before(m.run) {
		next.y++
	}
	left := int(next.time().Sub(m.run) / (24 * time.Hour))
	i := 1
	for i < len(seasons)-1 && left >= seasons[i] {
		i++
	}
	years := next.y - d.y
	for range maxTries {
		to := dayOf(m.run.AddDate(0, 0, m.days+seasons[i-1]+m.rand.IntN(seasons[i]-seasons[i-1])))
		by := years
		if years > 4 || years < -4 {
			by += m.rand.IntN(7) - 3
		}
		to.y -= by
		t := to.time()
		if to.valid() && (to.m != d.m || to.d != d.d) && t.Before(m.run.AddDate(0, 0, m.days)) == d.time().Before(m.run) {
			return to, true
		}
	}
	return day{}, false
}

// yearFor is the year that brings a day without one closest to the run.
func (m *moves) yearFor(month, d int) int {
	best, gap := 0, time.Duration(1<<62)
	run := m.run
	if run.IsZero() {
		run = time.Now()
	}
	for y := run.Year() - 1; y <= run.Year()+1; y++ {
		if c := (day{y, month, d}); c.valid() {
			if g := c.time().Sub(run).Abs(); g < gap {
				best, gap = y, g
			}
		}
	}
	return best
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func like(n int, old, beside string) string {
	if len(old) == 2 && (old[0] == '0' || beside == "" || len(beside) == 2) {
		return fmt.Sprintf("%02d", n)
	}
	return strconv.Itoa(n)
}

func likeName(n int, old string) string {
	list := months[strings.ToLower(old)].list
	if list == nil {
		return old
	}
	return cased(list[n-1], old)
}

// cased writes a word with the capitals of another.
func cased(word, as string) string {
	of := []rune(as)
	all := len(of) > 1 && strings.ToUpper(as) == as && strings.ToLower(as) != as
	out := []rune(word)
	for i := range out {
		if all || i < len(of) && unicode.IsUpper(of[i]) {
			out[i] = unicode.ToUpper(out[i])
		}
	}
	return string(out)
}

func ordinal(n int, old string) string {
	if old == "" || old == "." {
		return old
	}
	s := "th"
	if n < 11 || n > 13 {
		switch n % 10 {
		case 1:
			s = "st"
		case 2:
			s = "nd"
		case 3:
			s = "rd"
		}
	}
	return cased(s, old)
}

type dateForm struct {
	re    *regexp.Regexp
	write func(m *moves, g []string) (string, bool)
}

var dateForms = []dateForm{
	{tightTime, func(m *moves, g []string) (string, bool) { return m.tight(g) }},
	{isoDate, func(m *moves, g []string) (string, bool) {
		d := day{atoi(g[1]), atoi(g[3]), atoi(g[5])}
		if !d.valid() || g[2] != g[4] {
			return "", false
		}
		to := m.move(d)
		return fmt.Sprintf("%04d%s%s%s%s", to.y, g[2], like(to.m, g[3], g[5]), g[4], like(to.d, g[5], g[3])), true
	}},
	{dayFirst, func(m *moves, g []string) (string, bool) {
		a, b, y := atoi(g[1]), atoi(g[3]), atoi(g[5])
		if g[2] != g[4] {
			return "", false
		}
		if len(g[5]) == 2 {
			if y += 2000; !m.run.IsZero() && y > m.run.Year()+20 {
				y -= 100
			}
		}
		us := g[2] == "/" && (m.monthFirst || b > 12)
		if us {
			a, b = b, a
		}
		d := day{y, b, a}
		if !d.valid() {
			return "", false
		}
		to := m.move(d)
		x, z := like(to.d, g[1], g[3]), like(to.m, g[3], g[1])
		if us {
			x, z = like(to.m, g[1], g[3]), like(to.d, g[3], g[1])
		}
		year := strconv.Itoa(to.y)
		return x + g[2] + z + g[4] + year[len(year)-len(g[5]):], true
	}},
	{tightDate, func(m *moves, g []string) (string, bool) { return m.tight(append(g, "")) }},
	{dayMonth, func(m *moves, g []string) (string, bool) {
		n, y := months[strings.ToLower(g[4])].n, atoi(g[7])
		if g[7] == "" {
			y = m.yearFor(n, atoi(g[1]))
		}
		d := day{y, n, atoi(g[1])}
		if !d.valid() {
			return "", false
		}
		to := m.move(d)
		out := like(to.d, g[1], "x") + ordinal(to.d, g[2]) + g[3] + likeName(to.m, g[4]) + g[5]
		if g[7] != "" {
			out += g[6] + strconv.Itoa(to.y)
		}
		return out, true
	}},
	{monthDay, func(m *moves, g []string) (string, bool) {
		n, y := months[strings.ToLower(g[1])].n, atoi(g[6])
		if g[6] == "" {
			y = m.yearFor(n, atoi(g[3]))
		}
		d := day{y, n, atoi(g[3])}
		if !d.valid() {
			return "", false
		}
		to := m.move(d)
		out := likeName(to.m, g[1]) + g[2] + like(to.d, g[3], "x") + ordinal(to.d, g[4])
		if g[6] != "" {
			out += g[5] + strconv.Itoa(to.y)
		}
		return out, true
	}},
	{monthYear, func(m *moves, g []string) (string, bool) {
		d := day{atoi(g[3]), months[strings.ToLower(g[1])].n, 15}
		if !d.valid() {
			return "", false
		}
		to := m.move(d)
		return likeName(to.m, g[1]) + g[2] + strconv.Itoa(to.y), true
	}},
	{dayDotDate, func(m *moves, g []string) (string, bool) {
		n, d := atoi(g[2]), atoi(g[1])
		if n < 1 || n > 12 {
			return "", false
		}
		at := day{m.yearFor(n, d), n, d}
		if !at.valid() {
			return "", false
		}
		to := m.move(at)
		return like(to.d, g[1], g[2]) + "." + like(to.m, g[2], g[1]) + ".", true
	}},
}

func (m *moves) tight(g []string) (string, bool) {
	d := day{atoi(g[1]), atoi(g[2]), atoi(g[3])}
	if !d.valid() {
		return "", false
	}
	to := m.move(d)
	return fmt.Sprintf("%04d%02d%02d%s", to.y, to.m, to.d, g[4]), true
}

// alone says whether a date found in a text is not a part of a longer number or word.
func alone(text string, from, to int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:from])
	after, _ := utf8.DecodeRuneInString(text[to:])
	first, _ := utf8.DecodeRuneInString(text[from:])
	last, _ := utf8.DecodeLastRuneInString(text[:to])
	if from > 0 && (unicode.IsDigit(before) || unicode.IsLetter(first) && unicode.IsLetter(before)) {
		return false
	}
	return to == len(text) || !unicode.IsDigit(after) && (!unicode.IsLetter(last) || !unicode.IsLetter(after))
}

// moment reads a number of seconds or parts of seconds since 1970.
func moment(digits string) (t time.Time, unit int64, ok bool) {
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return t, 0, false
	}
	switch len(digits) {
	case 10:
		unit = 1
	case 13:
		unit = 1e3
	case 16:
		unit = 1e6
	case 19:
		unit = 1e9
	default:
		return t, 0, false
	}
	return time.Unix(n/unit, 0).UTC(), unit, true
}

// moment moves a number that is a time near the run, or one that its field calls a time.
func (m *moves) moment(digits, key string) (string, bool) {
	t, unit, ok := moment(digits)
	if !ok || !m.near(t) && (!timeKey.MatchString(key) || t.Year() < 1990 || t.Year() > 2100) {
		return "", false
	}
	n, _ := strconv.ParseInt(digits, 10, 64)
	by := m.move(dayOf(t)).time().Sub(dayOf(t).time())
	return strconv.FormatInt(n+int64(by/time.Second)*unit, 10), true
}
