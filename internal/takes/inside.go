package takes

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

const (
	maxInside      = 5  // texts in texts
	maxInsideTries = 50 // places of one text where JSON may begin
	maxLeaves      = 200
)

var (
	coded     = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}={0,2}`)
	jsonStart = regexp.MustCompile(`\{\s*"|\[\s*[\[{"]`)
	textOfTag = regexp.MustCompile(`>([^<>]+)<|=["']([^"'<>]+)["']`)
)

// piece is JSON inside of a longer text, as it stands there or written as base64.
type piece struct {
	interval
	json []byte
	wrap func(b []byte) string
}

func decoded(s string) (b []byte, enc *base64.Encoding, ok bool) {
	enc = base64.RawStdEncoding
	if strings.ContainsAny(s, "-_") {
		enc = base64.RawURLEncoding
	}
	bare := strings.TrimRight(s, "=")
	if len(bare) < 4 {
		return nil, nil, false
	}
	head, err := enc.DecodeString(bare[:4])
	if err != nil || head[0] != '{' && head[0] != '[' {
		return nil, nil, false
	}
	b, err = enc.DecodeString(bare)
	if err != nil || !json.Valid(b) {
		return nil, nil, false
	}
	if len(bare) < len(s) {
		enc = enc.WithPadding(base64.StdPadding)
	}
	return b, enc, true
}

func pieces(s string) []piece {
	var out []piece
	if len(s) >= 16 {
		for _, m := range coded.FindAllStringIndex(s, -1) {
			b, enc, ok := decoded(s[m[0]:m[1]])
			if !ok {
				continue
			}
			out = append(out, piece{interval{m[0], m[1]}, b, func(b []byte) string {
				if b[0] == '{' {
					// A real token begins with the letters of `{"`; a stand-in should not look like one.
					b = append([]byte("{ "), b[1:]...)
				}
				return enc.EncodeToString(b)
			}})
		}
	}
	if !strings.ContainsAny(s, "{[") {
		return out
	}
	for at, try := 0, 0; at < len(s) && try < maxInsideTries; try++ {
		m := jsonStart.FindStringIndex(s[at:])
		if m == nil {
			break
		}
		from := at + m[0]
		var raw json.RawMessage
		if json.NewDecoder(strings.NewReader(s[from:])).Decode(&raw) != nil {
			at = from + 1
			continue
		}
		to := from + len(raw)
		at = to
		if !slices.ContainsFunc(out, func(p piece) bool { return p.from < to && from < p.to }) {
			out = append(out, piece{interval{from, to}, raw, func(b []byte) string { return string(b) }})
		}
	}
	return out
}

// Leaves are the texts and numbers of an answer an author can choose from, also those of JSON and HTML inside of it.
func Leaves(raw json.RawMessage) []string {
	var l leaves
	if v, ok := decode(raw); ok {
		l.walk(v, 0)
	}
	return l.list
}

type leaves struct {
	list []string
	seen map[string]bool
}

func (l *leaves) add(s string) {
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	if s = strings.TrimSpace(s); meaningful(s) && !l.seen[s] && len(l.list) < maxLeaves {
		l.seen[s] = true
		l.list = append(l.list, s)
	}
}

func (l *leaves) walk(v any, depth int) {
	switch v := v.(type) {
	case json.Number:
		if s := v.String(); len(digitsOf(s)) > 2 {
			l.add(s)
		}
	case []any:
		for _, x := range v {
			l.walk(x, depth)
		}
	case map[string]any:
		for _, k := range sortedKeys(v, nil) {
			if !slices.Contains([]string{"class", "resource", "package", "role"}, k) {
				l.walk(v[k], depth)
			}
		}
	case string:
		l.text(v, depth)
	}
}

func (l *leaves) text(s string, depth int) {
	if picture(s) || depth > maxInside {
		return
	}
	if v, ok := inJSON(s); ok {
		l.walk(v, depth+1)
		return
	}
	found := pieces(s)
	for _, p := range found {
		if v, ok := decode(p.json); ok {
			l.walk(v, depth+1)
		}
	}
	switch tags := textOfTag.FindAllStringSubmatch(s, maxLeaves); {
	case len(tags) > 0 && strings.Contains(s, "</"):
		for _, m := range tags {
			if len(pieces(m[1])) == 0 {
				l.add(m[1] + m[2])
			}
		}
	case len(found) == 0:
		l.add(s)
	}
}

// inJSON reads a text that is an object or a list and nothing else.
func inJSON(s string) (any, bool) {
	t := bytes.TrimSpace([]byte(s))
	if len(t) < 2 || t[0] != '{' && t[0] != '[' {
		return nil, false
	}
	return decode(t)
}
