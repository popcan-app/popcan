package takes

import (
	"bytes"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrTake = errors.New("takes: not a take")

const (
	maxDepth   = 200
	maxPicture = 256
	domain     = "example.org"
	// unusedCountry begins the stand-ins of phone numbers from abroad: no country has it.
	unusedCountry = "999"
	// noCountry begins the stand-ins of account numbers. Their check digits are right, since code looks at them.
	noCountry = "ZZ"
)

// Cleaner keeps one stand-in for each original in all takes of one share.
type Cleaner struct {
	said  spoken
	keep  spoken
	words *words
	moves *moves
	stay  map[string]bool
	today func() time.Time
	hosts map[string]string
	addrs map[string]string
	// counts are the lengths of the lists of the run that is cleaned.
	counts map[int]bool
	inside int
}

// Save remembers the stand-ins chosen so far; the function it gives forgets those chosen since.
func (c *Cleaner) Save() (back func()) {
	w, m := *c.words, *c.moves
	w.of, w.taken, w.nums = maps.Clone(w.of), maps.Clone(w.taken), maps.Clone(w.nums)
	m.far, m.seen = maps.Clone(m.far), maps.Clone(m.seen)
	hosts, addrs := maps.Clone(c.hosts), maps.Clone(c.addrs)
	return func() { *c.words, *c.moves, c.hosts, c.addrs = w, m, hosts, addrs }
}

// NewCleaner takes the files of the pack, of which only code counts, and the texts the author keeps.
func NewCleaner(code map[string]string, keep []string) *Cleaner {
	var seed [32]byte
	_, _ = crand.Read(seed[:])
	r := rand.New(rand.NewChaCha8(seed))
	c := &Cleaner{said: readCode(code), keep: spoken{names: map[string]bool{}, numbers: map[string]bool{}}, moves: newMoves(r), stay: map[string]bool{}, today: time.Now, hosts: map[string]string{}, addrs: map[string]string{}}
	for _, k := range keep {
		c.keep.literal(k)
		if d := digitsOf(k); d != "" && strings.Trim(k, "0123456789.,-+") == "" {
			c.keep.numbers[d] = true
		}
	}
	c.words = newWords(r, &c.said)
	return c
}

// Local says whether a replay runs a call for real in an empty scratch copy, so that takes do not hold it.
func Local(name string) bool {
	module, _, _ := strings.Cut(name, ".")
	return module == "db" || module == "storage" || module == "kv"
}

// foreignCalls answer with what an app, a site or a model wrote; the others with the fields of Popcan.
func foreignCall(name string) bool {
	module, fn, _ := strings.Cut(name, ".")
	return slices.Contains([]string{"appdata", "mcp", "ai"}, module) || module == "traffic" && (fn == "json" || fn == "replay")
}

// Clean leaves out what the calls were asked with: the code asks again, over the cleaned answers (Follow).
func (c *Cleaner) Clean(t Take) (clean Take, stayed []string, err error) {
	c.stay = map[string]bool{}
	first := c.moves.run.IsZero()
	if first {
		if len(t.Now) > 0 {
			c.moves.run = time.Unix(0, t.Now[0]).UTC().Truncate(24 * time.Hour)
		} else if on, err := time.Parse(time.DateOnly, t.On); err == nil {
			c.moves.run = on
		}
	}
	stopped, _, _ := strings.Cut(t.StoppedBefore, " in step ")
	if stopped != "" && !callText.MatchString(stopped) {
		return Take{}, nil, fmt.Errorf("%w: the run stopped before no call", ErrTake)
	}
	clean = Take{Format: Format, Ref: t.Ref, App: t.App, On: c.today().UTC().Format(time.DateOnly), StoppedBefore: stopped, Calls: []Call{}}
	for _, call := range t.Calls {
		c.order(call.Result)
	}
	c.relate(t)
	if first && !c.moves.run.IsZero() {
		if err := c.choose(t); err != nil {
			return Take{}, nil, err
		}
	}
	if clean.Params, err = c.json(t.Params, true); err != nil {
		return Take{}, nil, err
	}
	if clean.Settings, err = c.json(t.Settings, true); err != nil {
		return Take{}, nil, err
	}
	for _, n := range t.Now {
		clean.Now = append(clean.Now, n+int64(c.moves.days)*int64(24*time.Hour))
	}
	for _, call := range t.Calls {
		if call.Kind == "call" && Local(call.Name) {
			continue
		}
		to := Call{Kind: call.Kind, Name: call.Name}
		if call.Kind != "call" {
			to.Name = c.text(call.Name, "", false)
		}
		if to.Result, err = c.json(call.Result, foreignCall(call.Name)); err != nil {
			return Take{}, nil, err
		}
		if to.Error, err = c.json(call.Error, false); err != nil {
			return Take{}, nil, err
		}
		clean.Calls = append(clean.Calls, to)
	}
	return clean, slices.Sorted(maps.Keys(c.stay)), nil
}

// choose finds out which days near the run are in it, and moves them so that those of one month stay in one month.
func (c *Cleaner) choose(t Take) error {
	if c.moves.weeks == nil {
		back := c.Save()
		for _, call := range t.Calls {
			if _, err := c.json(call.Result, foreignCall(call.Name)); err != nil {
				return err
			}
		}
		seen := c.moves.seen
		back()
		c.stay = map[string]bool{}
		c.moves.weigh(seen)
	}
	c.moves.days = c.moves.weeks[c.moves.rand.IntN(len(c.moves.weeks))]
	return nil
}

// SameShape says whether a function returned the same over the cleaned answers as in the real run: the same shape, and wherever it
// answered with a text of its own, that text.
func (c *Cleaner) SameShape(real, cleaned json.RawMessage) bool {
	a, ok := decode(real)
	b, fine := decode(cleaned)
	return ok && fine && sameShape(a, b) && c.sameWords(a, b)
}

func (c *Cleaner) sameWords(a, b any) bool {
	switch a := a.(type) {
	case map[string]any:
		m, _ := b.(map[string]any)
		for k, v := range a {
			if !c.sameWords(v, m[k]) {
				return false
			}
		}
	case []any:
		l, _ := b.([]any)
		for i := range a {
			if !c.sameWords(a[i], l[i]) {
				return false
			}
		}
	case string:
		return a == b || !c.said.names[a]
	}
	return true
}

// order learns from an answer whether dates with slashes begin with the month.
func (c *Cleaner) order(raw []byte) {
	for _, g := range dayFirst.FindAllSubmatch(raw, -1) {
		if string(g[2]) == "/" && string(g[4]) == "/" && atoi(string(g[1])) <= 12 && atoi(string(g[3])) > 12 {
			c.moves.monthFirst = true
			return
		}
	}
}

func (c *Cleaner) json(raw json.RawMessage, foreign bool) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	return c.rewrite(raw, foreign)
}

func (c *Cleaner) rewrite(raw []byte, foreign bool) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var b bytes.Buffer
	if err := c.value(d, &b, foreign, "", 0); err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, ErrTake
	}
	return b.Bytes(), nil
}

func quote(b *bytes.Buffer, s string) {
	e := json.NewEncoder(b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	b.Truncate(b.Len() - 1)
}

// states are fields whose values are Popcan's own words, places holds positions on the screen.
var (
	states = map[string]bool{"class": true, "package": true, "role": true, "method": true, "status": true, "contentType": true, "encoding": true, "kind": true, "type": true, "state": true, "mime": true, "orientation": true}
	places = map[string]bool{"bounds": true, "x": true, "y": true, "width": true, "height": true, "displayId": true}
	plain  = regexp.MustCompile(`^[A-Za-z_][A-Za-z_-]*$`)
	androi = regexp.MustCompile(`^[A-Za-z][\w.]*:id/\w+$`)
	common = func() map[string]bool {
		out := map[string]bool{}
		for f := range strings.FieldsSeq(`id ids name title text value values key keys data items item rows row columns results result list total count page pages limit offset
			body headers url host path query status code error errors message type kind state date time created updated start end from to subject address email phone
			price amount currency quantity size width height image description label content children parent next previous first last rowsAffected truncated encoding sql base64`) {
			out[f] = true
		}
		return out
	}()
)

func (c *Cleaner) value(d *json.Decoder, b *bytes.Buffer, foreign bool, key string, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("%w: too deep", ErrTake)
	}
	t, err := d.Token()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTake, err)
	}
	switch t := t.(type) {
	case json.Delim:
		b.WriteByte(byte(t))
		for i := 0; d.More(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			k := key
			if t == '{' {
				name, err := d.Token()
				if err != nil {
					return fmt.Errorf("%w: %w", ErrTake, err)
				}
				k, _ = name.(string)
				quote(b, c.field(k, foreign))
				b.WriteByte(':')
			}
			if err := c.value(d, b, foreign || t == '{' && (k == "body" || k == "headers"), k, depth+1); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil {
			return fmt.Errorf("%w: %w", ErrTake, err)
		}
		b.WriteByte(byte(end.(json.Delim)))
	case string:
		switch {
		case !foreign && key == "resource" && androi.MatchString(t):
			quote(b, c.view(t))
		case !foreign && states[key]:
			if meaningful(t) {
				c.stay[t] = true
			}
			quote(b, t)
		case picture(t):
			quote(b, dataURL.FindString(t)+onePixel)
		case !foreign && key == "host":
			quote(b, c.host(t))
		case key == "sql":
			quote(b, c.sql(t))
		default:
			quote(b, c.text(t, key, foreign))
		}
	case json.Number:
		if !foreign && (states[key] || places[key]) {
			b.WriteString(t.String())
			break
		}
		b.WriteString(c.number(t.String(), key))
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case nil:
		b.WriteString("null")
	}
	return nil
}

// field cleans the name of a field: an object may be a list by person or by number.
func (c *Cleaner) field(name string, foreign bool) string {
	if c.said.names[name] || c.keep.names[name] || common[name] || !foreign && plain.MatchString(name) {
		return name
	}
	return c.text(name, "", foreign)
}

var (
	idPart   = regexp.MustCompile(`[A-Za-z]+|\d+`)
	longPart = regexp.MustCompile(`\d{3}`)
)

// view leaves the id of a view as it is, unless it has a number that the code does not: those are made while the app runs.
func (c *Cleaner) view(id string) string {
	from := strings.Index(id, ":id/") + len(":id/")
	if !longPart.MatchString(id[from:]) || c.said.names[id] || c.said.names[id[from:]] || c.keep.names[id] {
		c.stay[id] = true
		return id
	}
	kept := c.said.kept(id)
	var b strings.Builder
	at := 0
	for _, m := range idPart.FindAllStringIndex(id, -1) {
		if m[0] < from || within(kept, m[0], m[1]) {
			continue
		}
		part := id[m[0]:m[1]]
		b.WriteString(id[at:m[0]])
		switch {
		case part[0] > '9':
			b.WriteString(c.words.word(part))
		case len(part) >= 10 && c.words.nums[part] == "" && !c.words.only:
			c.words.nums[part] = unusedCountry + c.words.number(part[3:])
			fallthrough
		default:
			b.WriteString(c.number(part, ""))
		}
		at = m[1]
	}
	b.WriteString(id[at:])
	return b.String()
}

// onePixel is the picture in the place of every picture, so that code that asks for one still has it.
const onePixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

var dataURL = regexp.MustCompile(`^data:[\w/+.-]+;base64,`)

var base64Text = regexp.MustCompile(`^(?:data:[\w/+.-]+;base64,)?[A-Za-z0-9+/_-]+=*$`)

func picture(s string) bool {
	if len(s) <= maxPicture || strings.ContainsAny(s, " .\n") || !base64Text.MatchString(s) {
		return false
	}
	_, _, ok := decoded(s)
	return !ok
}

func (c *Cleaner) known(digits string) (inCode, kept bool) {
	return c.said.numbers[digits], c.keep.numbers[digits]
}

func (c *Cleaner) number(s, key string) string {
	digits := digitsOf(s)
	if strings.ContainsAny(s, "eE") {
		return s
	}
	whole := !strings.Contains(s, ".")
	inCode, kept := c.known(digits)
	switch {
	case inCode:
		return s
	case kept, whole && (len(digits) <= 2 || c.counted(digits)):
		c.stay[s] = true
		return s
	}
	if whole {
		if to, ok := c.moves.moment(digits, key); ok {
			return strings.Replace(s, digits, to, 1)
		}
	}
	return spread(s, c.words.number(digits))
}

// spread writes digits into the places of the digits of s.
func spread(s, digits string) string {
	at := 0
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return r
		}
		at++
		return rune(digits[at-1])
	}, s)
}

var quoted = regexp.MustCompile(`'(?:[^']|'')*'`)

func (c *Cleaner) sql(s string) string {
	return quoted.ReplaceAllStringFunc(s, func(m string) string { return "'" + c.text(m[1:len(m)-1], "", true) + "'" })
}

var (
	mail     = regexp.MustCompile(`[\p{L}\d._%+-]+@[\p{L}\d-]+(?:\.[\p{L}\d-]+)+`)
	link     = regexp.MustCompile(`(?i)\b(?:https?|wss?)://(?:[^\s/?#"'<>@]*@)?([\p{L}\d.-]+)`)
	bareHost = regexp.MustCompile(`(?i)\b[a-z\d-]+(?:\.[a-z\d-]+)*\.(?:com|org|net|io|app|dev|info|biz|de|at|ch|fr|es|it|nl|be|pl|cz|se|no|dk|fi|lt|lv|ee|ru|ua|by|uk|us|ca|au|jp|cn|br|pt|gr|eu|me|co|tv|shop|store|online|site)\b`)
	address4 = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
	uuid     = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	accountN = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?\b`)
	escaped  = regexp.MustCompile(`(?:%[89A-Fa-f][0-9A-Fa-f])+|%[0-7][0-9A-Fa-f]|\\u[0-9a-fA-F]{4}|&#x?[0-9a-fA-F]+;`)
	request  = regexp.MustCompile(`^(?:GET|HEAD|POST|PUT|PATCH|DELETE) `)
	entity   = regexp.MustCompile(`&[a-zA-Z]+;|</?[A-Za-z][\w:-]*|\\[nrt]`)
	attr     = regexp.MustCompile(`\s([A-Za-z][\w:-]*)=["']`)
	digitRun = regexp.MustCompile(`\d+(?:(?:\) ?| \(|[ .,'’/\-\x{a0}\x{202f}])\d+)*`)
	abroad   = regexp.MustCompile(`\+\d[\d \-()./]{6,}\d`)
	unitEnd  = regexp.MustCompile(`^\d{1,2}(\p{L}{1,3})$`)
)

type span struct {
	interval
	out string
}

// spans are the parts of a text that are decided, by their place.
type spans struct {
	list []span
}

func (s *spans) free(from, to int) bool {
	return !slices.ContainsFunc(s.list, func(x span) bool { return from < x.to && x.from < to })
}

func (s *spans) add(from, to int, out string) {
	s.list = append(s.list, span{interval{from, to}, out})
}

func within(list []interval, from, to int) bool {
	return slices.ContainsFunc(list, func(v interval) bool { return v.from <= from && to <= v.to })
}

// text cleans a text, or the JSON it holds.
func (c *Cleaner) text(s, key string, foreign bool) string {
	if !meaningful(s) {
		return s
	}
	if c.keep.names[s] {
		c.stay[s] = true
		return s
	}
	if c.inside++; c.inside > maxInside {
		c.inside--
		return c.words.mixed(s)
	}
	defer func() { c.inside-- }()
	if t := strings.TrimSpace(s); len(t) > 1 && (t[0] == '{' || t[0] == '[') && json.Valid([]byte(t)) {
		if out, err := c.rewrite([]byte(t), true); err == nil {
			return string(out)
		}
	}
	if c.said.names[s] {
		if c.said.idents[s] {
			c.stay[s] = true
		}
		return s
	}
	said := c.said.kept(s)
	mine := c.keep.kept(s)
	for _, v := range mine {
		c.stay[s[v.from:v.to]] = true
	}
	kept := joined(append(slices.Clone(said), mine...))
	if within(kept, 0, len(s)) {
		return s
	}
	var done spans
	each := func(re *regexp.Regexp, f func(m []int) (string, bool)) {
		for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
			if done.free(m[0], m[1]) && !within(kept, m[0], m[1]) {
				if out, ok := f(m); ok {
					done.add(m[0], m[1], out)
				}
			}
		}
	}
	for _, p := range pieces(s) {
		if out, err := c.rewrite(p.json, true); err == nil {
			done.add(p.from, p.to, p.wrap(out))
		}
	}
	each(uuid, func(m []int) (string, bool) { return c.words.mixed(s[m[0]:m[1]]), true })
	each(mail, func(m []int) (string, bool) { return c.mail(s[m[0]:m[1]], kept, m[0]), true })
	for _, m := range link.FindAllStringSubmatchIndex(s, -1) {
		if done.free(m[2], m[3]) && !within(kept, m[2], m[3]) {
			done.add(m[0], m[2], s[m[0]:m[0]+strings.Index(s[m[0]:m[1]], "://")+3])
			done.add(m[2], m[3], c.host(s[m[2]:m[3]]))
		} else if done.free(m[0], m[2]) {
			done.add(m[0], m[2], s[m[0]:m[0]+strings.Index(s[m[0]:m[1]], "://")+3])
		}
	}
	each(accountN, func(m []int) (string, bool) {
		return c.words.account(s[m[0]:m[1]]), account(s[m[0]:m[1]])
	})
	for _, f := range dateForms {
		for at := 0; at < len(s); {
			m := f.re.FindStringSubmatchIndex(s[at:])
			if m == nil {
				break
			}
			from, to := at+m[0], at+m[1]
			at += m[0] + 1
			if !done.free(from, to) || within(kept, from, to) || !alone(s, from, to) {
				continue
			}
			g := make([]string, len(m)/2)
			for i := range g {
				if m[2*i] >= 0 {
					g[i] = s[at-m[0]-1+m[2*i] : at-m[0]-1+m[2*i+1]]
				}
			}
			if out, ok := f.write(c.moves, g); ok {
				done.add(from, to, out)
				at = to
			}
		}
	}
	each(clockTime, func(m []int) (string, bool) {
		out := s[m[2]:m[3]]
		if m[4] >= 0 {
			frac := s[m[4]:m[5]]
			out += frac[:1] + c.words.number(frac[1:])
			out += s[m[5]:m[1]]
		} else {
			out += s[m[3]:m[1]]
		}
		return out, s[m[0]] == 'T' || s[m[0]] == 't' || alone(s, m[0], m[1])
	})
	each(address4, func(m []int) (string, bool) { return c.address(s[m[0]:m[1]]), true })
	each(bareHost, func(m []int) (string, bool) { return c.host(s[m[0]:m[1]]), true })
	each(escaped, func(m []int) (string, bool) { return c.escape(s[m[0]:m[1]]), !c.words.only })
	each(request, func(m []int) (string, bool) { return s[m[0]:m[1]], true })
	if strings.ContainsAny(s, `<&\`) {
		each(entity, func(m []int) (string, bool) { return s[m[0]:m[1]], true })
		if strings.Contains(s, "<") {
			each(attr, func(m []int) (string, bool) { return s[m[0]:m[1]], true })
		}
	}
	each(abroad, func(m []int) (string, bool) {
		t := s[m[0]:m[1]]
		for _, v := range kept {
			if v.from < m[1] && m[0] < v.to {
				return "", false
			}
		}
		if c.words.only && c.words.nums[digitsOf(t)[3:]] == "" {
			return t, true
		}
		return spread(t, unusedCountry+c.words.number(digitsOf(t)[3:])), true
	})
	for _, v := range kept {
		for from := v.from; from < v.to; {
			to := v.to
			for _, d := range done.list {
				if d.from <= from && from < d.to {
					from = d.to
				} else if d.from > from {
					to = min(to, d.from)
				}
			}
			if from < to {
				done.add(from, to, s[from:to])
			}
			from = max(from, to)
		}
	}
	slices.SortFunc(done.list, func(a, b span) int { return a.from - b.from })
	var b strings.Builder
	at := 0
	for _, v := range done.list {
		b.WriteString(c.rest(s[at:v.from], key))
		b.WriteString(v.out)
		at = v.to
	}
	b.WriteString(c.rest(s[at:], key))
	return b.String()
}

// rest cleans what is no date, address or text of the code: words, numbers and ids.
func (c *Cleaner) rest(s, key string) string {
	var b strings.Builder
	at := 0
	for at < len(s) {
		r, n := utf8.DecodeRuneInString(s[at:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			b.WriteString(s[at : at+n])
			at += n
			continue
		}
		end, letter, digit := at, false, false
		for end < len(s) {
			r, n := utf8.DecodeRuneInString(s[end:])
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
				break
			}
			letter = letter || unicode.IsLetter(r)
			digit = digit || unicode.IsDigit(r)
			end += n
		}
		token := s[at:end]
		switch {
		case letter && digit:
			if m := unitEnd.FindStringSubmatchIndex(token); m != nil {
				b.WriteString(c.number(token[:m[2]], "") + c.words.word(token[m[2]:]))
			} else {
				b.WriteString(c.words.mixed(token))
			}
		case letter:
			b.WriteString(c.words.word(token))
		default:
			m := digitRun.FindString(s[at:])
			if m == "" {
				b.WriteString(strings.Map(func(r rune) rune { return zeroOf(r) + rune(c.words.digit()-'0') }, token))
				break
			}
			if next, _ := utf8.DecodeRuneInString(s[at+len(m):]); unicode.IsLetter(next) && len(m) > len(token) {
				if i := strings.LastIndexFunc(m, func(r rune) bool { return !unicode.IsDigit(r) }); i > 0 {
					m = strings.TrimRightFunc(m[:i], func(r rune) bool { return !unicode.IsDigit(r) })
				}
			}
			b.WriteString(c.digits(m, key))
			end = at + len(m)
		}
		at = end
	}
	return b.String()
}

// digits cleans numbers that stand beside each other: one amount, phone or card, or several small ones.
func (c *Cleaner) digits(s, key string) string {
	all := digitsOf(s)
	groups := strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	if len(groups) == 1 {
		return c.number(s, key)
	}
	decimal := len(groups) == 2 && strings.ContainsAny(s, ".,")
	if inCode, kept := c.known(all); inCode || kept {
		if kept {
			c.stay[s] = true
		}
		return s
	}
	if decimal || len(all) >= 5 {
		return spread(s, c.words.number(all))
	}
	i := 0
	var b strings.Builder
	for i < len(s) {
		end := i
		for end < len(s) && s[end] >= '0' && s[end] <= '9' {
			end++
		}
		if end > i {
			b.WriteString(c.number(s[i:end], ""))
			i = end
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func (c *Cleaner) mail(s string, kept []interval, at int) string {
	i := strings.LastIndexByte(s, '@')
	local, host := s[:i], s[i+1:]
	to := host
	if !within(kept, at+i+1, at+len(s)) {
		to = c.host(host)
	}
	if !within(kept, at, at+i) {
		local = c.rest(local, "")
	}
	return local + "@" + to
}

// host is another address below example.org, unless the code names it.
func (c *Cleaner) host(s string) string {
	if !meaningful(s) || within(c.said.kept(s), 0, len(s)) {
		return s
	}
	if within(c.keep.kept(s), 0, len(s)) {
		c.stay[s] = true
		return s
	}
	if address4.FindString(s) == s {
		return c.address(s)
	}
	low := strings.ToLower(s)
	for _, l := range c.said.literals {
		if rest, ok := strings.CutSuffix(low, "."+l); ok && strings.Contains(l, ".") {
			return c.rest(rest, "") + "." + l
		}
	}
	if to, ok := c.hosts[low]; ok {
		return to
	}
	if c.words.only {
		return s
	}
	parts := strings.Split(low, ".")
	name := parts[max(0, len(parts)-2)]
	to := c.rest(name, "") + "." + domain
	c.hosts[low] = to
	return to
}

func (c *Cleaner) address(s string) string {
	to, ok := c.addrs[s]
	if !ok && c.words.only {
		return s
	}
	if !ok {
		to = "192.0.2." + strconv.Itoa(1+len(c.addrs)%254)
		c.addrs[s] = to
	}
	return to
}

// escape replaces letters and digits that are written as numbers.
func (c *Cleaner) escape(s string) string {
	text := s
	switch s[0] {
	case '%':
		if t, err := url.PathUnescape(s); err == nil {
			text = t
		}
	case '\\':
		text = unescape(s)
	case '&':
		n, base := strings.Trim(s, "&#;"), 10
		if rest, ok := strings.CutPrefix(strings.ToLower(n), "x"); ok {
			n, base = rest, 16
		}
		if v, err := strconv.ParseInt(n, base, 32); err == nil {
			text = string(rune(v))
		}
	}
	if !meaningful(text) && utf8.ValidString(text) {
		return s
	}
	if !utf8.ValidString(text) {
		return "x"
	}
	return c.rest(text, "")
}

// zeroOf is the zero of the digits r belongs to.
func zeroOf(r rune) rune {
	zero := r
	for r-zero < 9 && unicode.IsDigit(zero-1) {
		zero--
	}
	return zero
}
