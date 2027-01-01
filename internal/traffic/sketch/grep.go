package sketch

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	contextBytes = 80
	maxWalk      = 20000
)

// Match is one place a pattern matched inside a body: a JSON path for JSON, a form key,
// or a byte offset for text.
type Match struct {
	Path    string `json:"jsonPath,omitempty"`
	Offset  int    `json:"offset,omitempty"`
	Context string `json:"context"`
}

// Grep finds re in a decoded body. Credential fields and values are never searched.
func Grep(re *regexp.Regexp, p Part, limit int) []Match {
	if p.Err != nil || len(p.Body) == 0 || limit <= 0 {
		return nil
	}
	mt := mediaType(p.ContentType)
	switch {
	case isJSON(mt, p.Body):
		if v, ok := parseJSON(p.Body); ok {
			w := walker{re: re, limit: limit}
			w.walk(v, "$")
			return w.out
		}
	case mt == "application/x-www-form-urlencoded":
		return grepForm(re, string(p.Body), limit)
	}
	if !utf8.Valid(p.Body) {
		return nil
	}
	return GrepText(re, string(p.Body), limit)
}

// GrepText finds re in plain text with context around each match.
func GrepText(re *regexp.Regexp, s string, limit int) []Match {
	var out []Match
	for _, loc := range re.FindAllStringIndex(s, limit) {
		out = append(out, Match{Offset: loc[0], Context: around(s, loc[0], loc[1])})
	}
	return out
}

func around(s string, a, b int) string {
	lo, hi := max(0, a-contextBytes), min(len(s), b+contextBytes)
	for lo > 0 && !utf8.RuneStart(s[lo]) {
		lo--
	}
	for hi < len(s) && !utf8.RuneStart(s[hi]) {
		hi++
	}
	out := strings.Join(strings.Fields(s[lo:hi]), " ")
	if lo > 0 {
		out = "…" + out
	}
	if hi < len(s) {
		out += "…"
	}
	return out
}

type walker struct {
	re    *regexp.Regexp
	limit int
	steps int
	out   []Match
}

func (w *walker) walk(v any, path string) {
	if len(w.out) >= w.limit || w.steps > maxWalk {
		return
	}
	w.steps++
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if SecretKey(k) {
				continue
			}
			w.walk(x[k], path+pathKey(k))
		}
	case []any:
		for i, e := range x {
			w.walk(e, path+"["+strconv.Itoa(i)+"]")
		}
	case string:
		w.leaf(maskText(x), path, SecretValue(x))
	case json.Number:
		w.leaf(x.String(), path, false)
	case bool:
		w.leaf(strconv.FormatBool(x), path, false)
	}
}

func (w *walker) leaf(s, path string, secret bool) {
	if secret {
		return
	}
	if loc := w.re.FindStringIndex(s); loc != nil {
		w.out = append(w.out, Match{Path: path, Context: around(s, loc[0], loc[1])})
	}
}

func pathKey(k string) string {
	if k != "" && allOf(k, func(r rune) bool { return isAlnum(r) || r == '_' || r == '$' }) && !isDigit(rune(k[0])) {
		return "." + k
	}
	return "[" + strconv.Quote(k) + "]"
}

func grepForm(re *regexp.Regexp, s string, limit int) []Match {
	q, err := url.ParseQuery(s)
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out []Match
	for _, k := range keys {
		for _, v := range q[k] {
			if len(out) >= limit {
				return out
			}
			if SecretKey(k) || SecretValue(v) {
				continue
			}
			if loc := re.FindStringIndex(v); loc != nil {
				out = append(out, Match{Path: k, Context: around(v, loc[0], loc[1])})
			}
		}
	}
	return out
}

// Select returns the part of a JSON value at a simple path: $.a.b[2] or $.items[0:3].
func Select(v any, path string) (any, bool) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$")
	for path != "" {
		switch path[0] {
		case '.':
			end := strings.IndexAny(path[1:], ".[")
			if end < 0 {
				end = len(path) - 1
			}
			m, ok := v.(map[string]any)
			if !ok {
				return nil, false
			}
			if v, ok = m[path[1:1+end]]; !ok {
				return nil, false
			}
			path = path[1+end:]
		case '[':
			end := strings.IndexByte(path, ']')
			if end < 0 {
				return nil, false
			}
			in := path[1:end]
			path = path[end+1:]
			if k, err := strconv.Unquote(in); err == nil {
				m, ok := v.(map[string]any)
				if !ok {
					return nil, false
				}
				if v, ok = m[k]; !ok {
					return nil, false
				}
				continue
			}
			arr, ok := v.([]any)
			if !ok {
				return nil, false
			}
			if a, b, isSlice := strings.Cut(in, ":"); isSlice {
				lo, hi := atoi(a, 0), atoi(b, len(arr))
				lo, hi = max(0, min(lo, len(arr))), max(0, min(hi, len(arr)))
				if lo > hi {
					lo = hi
				}
				v = arr[lo:hi]
				continue
			}
			i, err := strconv.Atoi(in)
			if err != nil || i < 0 || i >= len(arr) {
				return nil, false
			}
			v = arr[i]
		default:
			return nil, false
		}
	}
	return v, true
}

func atoi(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// Masked returns a JSON value with credential fields and values replaced.
func Masked(v any) any {
	return mask(v, 0)
}

func mask(v any, depth int) any {
	if depth > 64 {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if SecretKey(k) {
				out[k] = Redacted
				continue
			}
			out[k] = mask(e, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = mask(e, depth+1)
		}
		return out
	case string:
		if SecretValue(x) {
			return Redacted
		}
		return maskText(x)
	}
	return v
}

// JSON parses a decoded JSON body.
func JSON(p Part) (any, bool) {
	if p.Err != nil || !isJSON(mediaType(p.ContentType), p.Body) {
		return nil, false
	}
	return parseJSON(p.Body)
}
