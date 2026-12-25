package signin

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	// Hidden stands where a secret was.
	Hidden = "[secret]"
	// MinMasked is the shortest secret looked for inside other text; a shorter one would hide ordinary words and numbers.
	MinMasked = 4
	minCut    = 6
	maxMasked = 5000
)

// Mask hides the values the server typed, or is about to type, in whatever agents and records get.
type Mask struct {
	now func() time.Time
	mu  sync.RWMutex
	all map[string]masked
	// typed are the fields a secret was typed into: an app may show one, and one changed letter would make it another value.
	typed map[typedField]time.Time
}

type typedField struct{ pkg, id string }

type masked struct {
	until time.Time
	forms []string
}

func NewMask(now func() time.Time) *Mask {
	return &Mask{now: now, all: map[string]masked{}, typed: map[typedField]time.Time{}}
}

func (m *Mask) Add(value string, until time.Time) {
	if value == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.all[value]; ok {
		if until.After(old.until) {
			old.until = until
			m.all[value] = old
		}
		return
	}
	if len(m.all) >= maxMasked {
		m.sweep()
	}
	m.all[value] = masked{until: until, forms: forms(value)}
}

func (m *Mask) sweep() {
	now := m.now()
	for v, e := range m.all {
		if !e.until.After(now) {
			delete(m.all, v)
		}
	}
	for f, until := range m.typed {
		if !until.After(now) {
			delete(m.typed, f)
		}
	}
}

// Typed hides whatever stands in a text field from now on. A field without an id stands for all such fields of its app.
func (m *Mask) Typed(pkg, id string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.typed[typedField{pkg, id}] = m.now().Add(GrantTTL)
}

func (m *Mask) holdsTyped(n deviceapi.Node, pkg string) bool {
	if !n.Editable || n.Text == "" {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	pkg, now := cmp.Or(n.Package, pkg), m.now()
	for f, until := range m.typed {
		if f.id == n.ID && (f.pkg == pkg || pkg == "") && until.After(now) {
			return true
		}
	}
	return false
}

func (m *Mask) Active() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	for _, e := range m.all {
		if e.until.After(now) {
			return true
		}
	}
	return false
}

func jsonForm(s string, escapeHTML bool) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(escapeHTML)
	_ = e.Encode(s)
	out := strings.TrimSuffix(b.String(), "\n")
	return out[1 : len(out)-1]
}

// base64Forms are the parts of an encoding of text around s that s alone decides, for each of its three alignments.
func base64Forms(s string) []string {
	var out []string
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		for pad := range 3 {
			full := enc.EncodeToString(append(make([]byte, pad), s...))
			from := (pad*8 + 5) / 6
			to := (pad + len(s)) * 8 / 6
			if to-from >= 8 {
				out = append(out, full[from:to])
			}
		}
	}
	return out
}

// cardForms are the ways an app writes the number of a card.
func cardForms(s string) []string {
	digits := strings.NewReplacer(" ", "", "-", "", "\u00a0", "").Replace(s)
	if len(digits) < 12 || len(digits) > 19 || strings.Trim(digits, "0123456789") != "" {
		return nil
	}
	fours := []string{}
	for rest := digits; rest != ""; {
		n := min(4, len(rest))
		fours, rest = append(fours, rest[:n]), rest[n:]
	}
	groups := [][]string{{digits}, fours}
	if len(digits) == 15 {
		groups = append(groups, []string{digits[:4], digits[4:10], digits[10:]})
	}
	var out []string
	for _, g := range groups {
		for _, sep := range []string{" ", "-", "\u00a0", "  "} {
			out = append(out, strings.Join(g, sep))
		}
	}
	return out
}

func forms(s string) []string {
	if utf8.RuneCountInString(s) < MinMasked {
		return nil
	}
	out := []string{s, url.QueryEscape(s), url.PathEscape(s), html.EscapeString(s)}
	for _, h := range []bool{true, false} {
		one := jsonForm(s, h)
		out = append(out, one, jsonForm(one, h), jsonForm(jsonForm(one, h), h))
	}
	out = append(out, strings.ToLower(url.QueryEscape(s)))
	out = append(out, base64Forms(s)...)
	out = append(out, cardForms(s)...)
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return slices.Compact(out)
}

func (m *Mask) live() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	var out []string
	for _, e := range m.all {
		if e.until.After(now) {
			out = append(out, e.forms...)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

var cutMarks = []string{"…", "\n[truncated]", "...", `"`, `\`}

func (m *Mask) Text(s string) string {
	if m == nil || s == "" {
		return s
	}
	for _, f := range m.live() {
		if len(f) > minCut && !strings.Contains(s, f[:minCut]) {
			continue
		}
		s = hideCut(strings.ReplaceAll(s, f, Hidden), f)
	}
	return s
}

// Start is Text for a text that goes on: an end that may be the start of a secret is left out until more of it is there.
func (m *Mask) Start(s string) string {
	if m == nil || s == "" {
		return s
	}
	all := m.live()
	for held := -1; held != 0; s = s[:len(s)-held] {
		held = 0
		for _, f := range all {
			for n := min(len(f)-1, len(s)); n > held; n-- {
				if strings.HasSuffix(s, f[:n]) {
					held = n
				}
			}
		}
	}
	return m.Text(s)
}

// plainWord says that the first n bytes of a secret are letters and at most half of it. Where nothing marks a cut, that is
// an ordinary word far more often than a cut secret, and it gives little of one away.
func plainWord(f string, n int) bool {
	return 2*n <= len(f) && strings.IndexFunc(f[:n], func(r rune) bool { return (r|0x20) < 'a' || (r|0x20) > 'z' }) < 0
}

// hideCut hides the start of a secret that a length limit cut off. The name of a JSON field is not cut off, and neither
// is a plain word at the end of a text.
func hideCut(s, f string) string {
	if len(f) <= minCut {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, f[:minCut])
		if i < 0 {
			break
		}
		n := minCut
		for n < len(f) && i+n < len(s) && s[i+n] == f[n] {
			n++
		}
		rest := s[i+n:]
		marked := slices.ContainsFunc(cutMarks, func(mark string) bool { return strings.HasPrefix(rest, mark) })
		after := strings.TrimLeft(rest, `\`)
		cut := strings.HasPrefix(after, "n[truncated]") || strings.HasPrefix(after, "u2026")
		word := (rest == "" || rest[0] == '"' || rest[0] == '\\') && !cut && plainWord(f, n)
		if name := strings.HasPrefix(after, `":`); !word && (rest == "" || marked && !name) {
			b.WriteString(s[:i] + Hidden)
			s = rest
		} else {
			b.WriteString(s[:i+1])
			s = s[i+1:]
		}
	}
	return b.String() + s
}

// Exactly is true for a whole value that is a secret, however short.
func (m *Mask) Exactly(s string) bool {
	if m == nil || s == "" {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.all[s]
	return ok && e.until.After(m.now())
}

func (m *Mask) Holds(s string) bool { return m.Exactly(s) || m.Text(s) != s }

// Bytes masks text and JSON; other bytes, such as pictures, pass as they are. JSON stays JSON: a number that
// is a secret becomes a string.
func (m *Mask) Bytes(b []byte) []byte {
	if m == nil || len(b) == 0 || !utf8.Valid(b) {
		return b
	}
	s := m.Text(string(b))
	if s == string(b) {
		return b
	}
	if json.Valid(b) && !json.Valid([]byte(s)) {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var v any
		if d.Decode(&v) != nil {
			return []byte(`null`)
		}
		out, err := json.Marshal(m.walk(v))
		if err != nil {
			return []byte(`null`)
		}
		return out
	}
	return []byte(s)
}

func (m *Mask) walk(v any) any {
	switch x := v.(type) {
	case string:
		return m.Text(x)
	case json.Number:
		if s := m.Text(x.String()); s != x.String() {
			return s
		}
	case []any:
		for i := range x {
			x[i] = m.walk(x[i])
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[m.Text(k)] = m.walk(e)
		}
		return out
	}
	return v
}

// Value is a copy of v with every string in it masked. Names of struct fields are not v's content and stay.
func Value[T any](m *Mask, v T) T {
	if !m.Active() {
		return v
	}
	m.value(reflect.ValueOf(&v).Elem())
	return v
}

// value masks in place; whatever v shares with the original is copied first.
func (m *Mask) value(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(m.field(v.String()))
	case reflect.Struct:
		for _, f := range v.Fields() {
			if f.CanSet() {
				m.value(f)
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			m.value(v.Index(i))
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			v.SetBytes(m.Bytes(v.Bytes()))
			return
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(out, v)
		for i := range out.Len() {
			m.value(out.Index(i))
		}
		v.Set(out)
	case reflect.Map:
		if v.IsNil() {
			return
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for k, e := range v.Seq2() {
			out.SetMapIndex(m.copied(k), m.copied(e))
		}
		v.Set(out)
	case reflect.Pointer:
		if !v.IsNil() {
			out := reflect.New(v.Type().Elem())
			out.Elem().Set(m.copied(v.Elem()))
			v.Set(out)
		}
	case reflect.Interface:
		if e := v.Elem(); e.IsValid() {
			if (e.CanInt() || e.CanUint() || e.CanFloat()) && v.NumMethod() == 0 && m.Holds(fmt.Sprint(e.Interface())) {
				v.Set(reflect.ValueOf(Hidden))
				return
			}
			v.Set(m.copied(e))
		}
	}
}

func (m *Mask) copied(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	m.value(out)
	return out
}
