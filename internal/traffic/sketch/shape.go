package sketch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxDepth     = 6
	maxKeys      = 40
	arraySample  = 20
	sampleRunes  = 40
	maxEnum      = 5
	maxEnumRunes = 16
	maxNodes     = 4096
)

type shape struct {
	seen    int
	null    bool
	bools   bool
	nums    bool
	strs    bool
	obj     *object
	arr     *array
	sample  string
	numS    string
	boolS   string
	formats map[string]bool
	enums   []string
	noEnum  bool
	secret  bool
}

type object struct {
	n      int
	fields map[string]*shape
	order  []string
}

type array struct {
	n     int
	len   int
	elem  *shape
	empty bool
}

type builder struct{ nodes int }

func (b *builder) add(s *shape, v any, key string, depth int) {
	s.seen++
	if b.nodes++; b.nodes > maxNodes {
		return
	}
	if key != "" && SecretKey(key) {
		s.secret = true
		return
	}
	switch x := v.(type) {
	case nil:
		s.null = true
	case bool:
		s.bools = true
		if s.boolS == "" {
			s.boolS = strconv.FormatBool(x)
		}
	case json.Number:
		s.nums = true
		if s.numS == "" {
			s.numS = x.String()
		}
	case string:
		if SecretValue(x) {
			s.secret = true
			return
		}
		x = maskText(x)
		s.strs = true
		if s.sample == "" {
			s.sample = x
		}
		if f := format(x); f != "" {
			if s.formats == nil {
				s.formats = map[string]bool{}
			}
			s.formats[f] = true
		}
		b.enum(s, x)
	case map[string]any:
		if depth >= maxDepth {
			if s.obj == nil {
				s.obj = &object{fields: map[string]*shape{}}
			}
			s.obj.n++
			return
		}
		if s.obj == nil {
			s.obj = &object{fields: map[string]*shape{}}
		}
		s.obj.n++
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			f := s.obj.fields[k]
			if f == nil {
				if len(s.obj.fields) >= 256 {
					continue
				}
				f = &shape{}
				s.obj.fields[k] = f
				s.obj.order = append(s.obj.order, k)
			}
			b.add(f, x[k], k, depth+1)
		}
	case []any:
		if s.arr == nil {
			s.arr = &array{len: len(x)}
		}
		s.arr.n++
		if len(x) == 0 {
			s.arr.empty = true
		}
		if depth >= maxDepth {
			return
		}
		for i, e := range x {
			if i >= arraySample {
				break
			}
			if s.arr.elem == nil {
				s.arr.elem = &shape{}
			}
			b.add(s.arr.elem, e, "", depth+1)
		}
	}
}

func (b *builder) enum(s *shape, v string) {
	if s.noEnum {
		return
	}
	if utf8.RuneCountInString(v) > maxEnumRunes || strings.ContainsAny(v, " \n") {
		s.noEnum, s.enums = true, nil
		return
	}
	if slices.Contains(s.enums, v) {
		return
	}
	if len(s.enums) >= maxEnum {
		s.noEnum, s.enums = true, nil
		return
	}
	s.enums = append(s.enums, v)
}

func format(s string) string {
	switch {
	case len(s) > 2048:
		return ""
	case strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://"):
		return "url"
	case uuidLike(s):
		return "uuid"
	}
	if len(s) >= 10 && len(s) <= 35 && isDigit(rune(s[0])) {
		for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
			if _, err := time.Parse(l, s); err == nil {
				return "iso-date"
			}
		}
	}
	if strings.Contains(s, "@") && !strings.ContainsAny(s, " <>") {
		if a, err := mail.ParseAddress(s); err == nil && a.Address == s {
			return "email"
		}
	}
	return ""
}

type opts struct {
	samples  bool
	presence bool
	plain    bool
	depth    int
	limit    int
}

func (o opts) full(b *strings.Builder) bool { return o.limit > 0 && b.Len() > o.limit }

func (s *shape) render(b *strings.Builder, o opts, depth int) {
	if o.full(b) {
		return
	}
	if s.secret {
		b.WriteString(Redacted)
		return
	}
	var alts []string
	if s.obj != nil {
		var ob strings.Builder
		s.obj.render(&ob, o, depth)
		alts = append(alts, ob.String())
	}
	if s.arr != nil {
		var ab strings.Builder
		s.arr.render(&ab, o, depth)
		alts = append(alts, ab.String())
	}
	if s.strs {
		alts = append(alts, s.strKind(o))
	}
	if s.nums {
		alts = append(alts, s.leaf("num", s.numS, o))
	}
	if s.bools {
		alts = append(alts, s.leaf("bool", s.boolS, o))
	}
	if s.null {
		alts = append(alts, "null")
	}
	if len(alts) == 0 {
		alts = append(alts, "?")
	}
	b.WriteString(strings.Join(alts, "|"))
}

func (s *shape) leaf(kind, sample string, o opts) string {
	if o.samples && sample != "" {
		return sample
	}
	return kind
}

func (s *shape) strKind(o opts) string {
	if !o.plain && len(s.enums) >= 2 && !s.noEnum && s.seen > len(s.enums) {
		q := make([]string, len(s.enums))
		for i, e := range s.enums {
			q[i] = strconv.Quote(e)
		}
		return strings.Join(q, "|")
	}
	if len(s.formats) == 1 {
		for f := range s.formats {
			if o.samples {
				return f + " " + strconv.Quote(cut(s.sample, sampleRunes))
			}
			return f
		}
	}
	if o.samples {
		return strconv.Quote(cut(s.sample, sampleRunes))
	}
	return "str"
}

func (ob *object) render(b *strings.Builder, o opts, depth int) {
	if depth >= o.depth || len(ob.fields) == 0 && ob.n > 0 && depth >= maxDepth {
		b.WriteString("{…}")
		return
	}
	b.WriteByte('{')
	for i, k := range ob.order {
		if i >= maxKeys {
			fmt.Fprintf(b, ", …+%d keys", len(ob.order)-maxKeys)
			break
		}
		if o.full(b) {
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		f := ob.fields[k]
		b.WriteString(fieldName(k))
		if f.seen < ob.n {
			b.WriteByte('?')
			if o.presence {
				fmt.Fprintf(b, "%d%%", f.seen*100/ob.n)
			}
		}
		b.WriteString(": ")
		f.render(b, o, depth+1)
	}
	b.WriteByte('}')
}

func fieldName(k string) string {
	k = cut(k, 40)
	if k != "" && allOf(k, func(r rune) bool { return isAlnum(r) || r == '_' || r == '$' }) {
		return k
	}
	return strconv.Quote(k)
}

func (a *array) render(b *strings.Builder, o opts, depth int) {
	if a.elem == nil {
		b.WriteString("[]")
		return
	}
	if depth >= o.depth {
		fmt.Fprintf(b, "[%d×…]", a.len)
		return
	}
	fmt.Fprintf(b, "[%d×", a.len)
	a.elem.render(b, o, depth+1)
	b.WriteByte(']')
}

func cut(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	r := []rune(s)
	return string(r[:runes]) + "…"
}

func hash(s *shape) string {
	var b strings.Builder
	s.render(&b, opts{plain: true, depth: maxDepth + 1}, 0)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:3])
}
