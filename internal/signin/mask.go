package signin

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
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
}

type masked struct {
	until time.Time
	forms []string
}

func NewMask(now func() time.Time) *Mask { return &Mask{now: now, all: map[string]masked{}} }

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

// hideCut hides the start of a secret that a length limit cut off.
func hideCut(s, f string) string {
	if len(f) <= minCut {
		return s
	}
	for n := len(f) - 1; n >= minCut; n-- {
		p := f[:n]
		if strings.HasSuffix(s, p) {
			return s[:len(s)-n] + Hidden
		}
		for _, mark := range cutMarks {
			s = strings.ReplaceAll(s, p+mark, Hidden+mark)
		}
	}
	return s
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
func (m *Mask) Bytes(b []byte) []byte { return m.bytes(b, true) }

func (m *Mask) bytes(b []byte, numbers bool) []byte {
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
		out, err := json.Marshal(m.walk(v, numbers))
		if err != nil {
			return []byte(`null`)
		}
		return out
	}
	return []byte(s)
}

func (m *Mask) walk(v any, numbers bool) any {
	switch x := v.(type) {
	case string:
		return m.Text(x)
	case json.Number:
		if s := m.Text(x.String()); numbers && s != x.String() {
			return s
		}
	case []any:
		for i := range x {
			x[i] = m.walk(x[i], numbers)
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[m.Text(k)] = m.walk(e, numbers)
		}
		return out
	}
	return v
}

// Value masks every string inside a value that survives JSON.
func Value[T any](m *Mask, v T) T {
	if !m.Active() {
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out T
	clean := m.bytes(b, false)
	if bytes.Equal(clean, b) {
		return v
	}
	if json.Unmarshal(clean, &out) != nil {
		var zero T
		return zero
	}
	return out
}
