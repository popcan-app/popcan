package phonefit

import (
	"encoding/binary"
	"errors"
	"slices"
)

// ErrFormat: a file of Android's package manager is not in the one form this package knows, so nothing was changed.
var ErrFormat = errors.New("phonefit: a list of apps in the data cannot be read")

const (
	magic = "ABX\x00"

	eventStart = 2
	eventEnd   = 3
	eventAttr  = 15

	typeNull     = 0x10
	typeString   = 0x20
	typeInterned = 0x30
	typeHex      = 0x40
	typeBase64   = 0x50
	typeInt      = 0x60
	typeIntHex   = 0x70
	typeLong     = 0x80
	typeLongHex  = 0x90
	typeFloat    = 0xa0
	typeDouble   = 0xb0
	typeTrue     = 0xc0
	typeFalse    = 0xd0

	notInterned = 0xffff
	maxTokens   = 1 << 23
)

// token is one step of Android's binary XML. Name is only there for an attribute, and a start or an end has its tag as Value.
type token struct {
	event, kind byte
	name        string
	value       []byte
}

func (t token) attr(name string) bool { return t.event == eventAttr && t.name == name }

func (t token) tag(event byte, name string) bool { return t.event == event && string(t.value) == name }

func (t token) number() int64 {
	switch len(t.value) {
	case 4:
		return int64(int32(binary.BigEndian.Uint32(t.value)))
	case 8:
		return int64(binary.BigEndian.Uint64(t.value))
	}
	return 0
}

type abxReader struct {
	b    []byte
	pool []string
	bad  bool
}

func (r *abxReader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.bad = true
		return nil
	}
	out := r.b[:n:n]
	r.b = r.b[n:]
	return out
}

func (r *abxReader) short() int {
	if b := r.take(2); b != nil {
		return int(binary.BigEndian.Uint16(b))
	}
	return 0
}

func (r *abxReader) interned() string {
	at := r.short()
	if at != notInterned {
		if at >= len(r.pool) {
			r.bad = true
			return ""
		}
		return r.pool[at]
	}
	s := string(r.take(r.short()))
	r.pool = append(r.pool, s)
	return s
}

func decodeABX(b []byte) ([]token, error) {
	if len(b) < len(magic) || string(b[:len(magic)]) != magic {
		return nil, ErrFormat
	}
	r := abxReader{b: b[len(magic):]}
	out := []token{}
	for len(r.b) > 0 && !r.bad {
		head := r.take(1)[0]
		t := token{event: head & 15, kind: head & 0xf0}
		if t.event == eventAttr {
			t.name = r.interned()
		}
		switch t.kind {
		case typeString, typeHex, typeBase64:
			t.value = r.take(r.short())
		case typeInterned:
			t.value = []byte(r.interned())
		case typeInt, typeIntHex, typeFloat:
			t.value = r.take(4)
		case typeLong, typeLongHex, typeDouble:
			t.value = r.take(8)
		case 0, typeNull, typeTrue, typeFalse:
		default:
			r.bad = true
		}
		if out = append(out, t); len(out) > maxTokens {
			return nil, ErrFormat
		}
	}
	if r.bad {
		return nil, ErrFormat
	}
	return out, nil
}

func encodeABX(list []token) []byte {
	out := []byte(magic)
	pool := map[string]int{}
	text := func(b []byte) { out = append(binary.BigEndian.AppendUint16(out, uint16(len(b))), b...) }
	intern := func(s string) {
		if at, ok := pool[s]; ok {
			out = binary.BigEndian.AppendUint16(out, uint16(at))
			return
		}
		if len(pool) < notInterned {
			pool[s] = len(pool)
		}
		out = binary.BigEndian.AppendUint16(out, notInterned)
		text([]byte(s))
	}
	for _, t := range list {
		out = append(out, t.event|t.kind)
		if t.event == eventAttr {
			intern(t.name)
		}
		switch t.kind {
		case typeString, typeHex, typeBase64:
			text(t.value)
		case typeInterned:
			intern(string(t.value))
		default:
			out = append(out, t.value...)
		}
	}
	return out
}

// attrs is where the attributes of the start at i end.
func attrs(list []token, i int) int {
	end := i + 1
	for end < len(list) && list[end].event == eventAttr {
		end++
	}
	return end
}

func attrOf(list []token, name string) (token, bool) {
	i := slices.IndexFunc(list, func(t token) bool { return t.attr(name) })
	if i < 0 {
		return token{}, false
	}
	return list[i], true
}
