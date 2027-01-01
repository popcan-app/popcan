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
	maxGrep      = 500000
)

// Match is one place a pattern matched inside a body: a JSON path for JSON, a form key,
// or a byte offset for text. Name says that only the name of the field matched.
type Match struct {
	Path    string `json:"jsonPath,omitempty"`
	Offset  int    `json:"offset,omitempty"`
	Context string `json:"context"`
	Name    bool   `json:"-"`
}

// Grep finds re in a decoded body: in values, in names of fields and in JSON as it is written, with white space or
// without. Matches of a name alone come last, once for all items of a list. Credential fields and values are never searched.
func Grep(re *regexp.Regexp, p Part, limit int) []Match {
	if p.Err != nil || len(p.Body) == 0 || limit <= 0 {
		return nil
	}
	mt := mediaType(p.ContentType)
	switch {
	case isJSON(mt, p.Body):
		if v, ok := parseJSON(p.Body); ok {
			return grepJSON(re, v, limit)
		}
	case mt == "application/x-www-form-urlencoded":
		return grepForm(re, string(p.Body), limit)
	}
	if !utf8.Valid(p.Body) {
		return nil
	}
	s := MaskBody(p)
	if out := GrepText(re, s, limit); len(out) > 0 {
		return out
	}
	for _, sep := range []string{`":`, `": `} {
		if out := GrepText(re, maskLoose(colons.ReplaceAllString(unescape.Replace(s), sep)), limit); len(out) > 0 {
			for i := range out {
				out[i].Offset = 0
			}
			return out
		}
	}
	return nil
}

var (
	colons   = regexp.MustCompile(`"\s*:\s*`)
	unescape = strings.NewReplacer(`\"`, `"`, `\/`, `/`)
)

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
	re     *regexp.Regexp
	spans  bool
	limit  int
	steps  int
	found  int
	out    []Match
	names  []Match
	listed map[string]bool
}

func grepJSON(re *regexp.Regexp, v any, limit int) []Match {
	w := walker{re: re, spans: strings.ContainsAny(re.String(), "\":.\\[{"), limit: limit, listed: map[string]bool{}}
	w.walk(v, "$", 0)
	if len(w.out) == 0 && len(w.names) == 0 && w.spans {
		s := encode(Masked(v))
		for _, s := range []string{s, colons.ReplaceAllString(s, `": `)} {
			if loc := re.FindStringIndex(s); loc != nil {
				return []Match{{Path: "$", Context: around(s, loc[0], loc[1])}}
			}
		}
	}
	out := slices.Concat(w.out, w.names)
	return out[:min(len(out), limit)]
}

func (w *walker) walk(v any, path string, depth int) {
	if len(w.out) >= w.limit || w.steps > maxGrep || depth > 64 {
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
			if SecretKey(k) || SecretValue(k) || len(w.out) >= w.limit {
				continue
			}
			at := path + pathKey(k)
			if !w.field(k, x[k], at) {
				w.walk(x[k], at, depth+1)
			}
		}
	case []any:
		for i, e := range x {
			at := path + "[" + strconv.Itoa(i) + "]"
			if !w.value(e, at) {
				w.walk(e, at, depth+1)
			}
		}
	default:
		if depth == 0 {
			w.value(x, path)
		}
	}
}

// value looks into a value that is no list or object.
func (w *walker) value(v any, path string) bool {
	s, secret := leaf(v)
	if s == "" || secret {
		return false
	}
	if in, ok := nested(s); ok {
		before := w.found
		if w.walk(in, path, 1); w.found > before {
			return true
		}
	}
	loc := w.re.FindStringIndex(s)
	if loc == nil && w.spans {
		if _, text := v.(string); text {
			s = encode(s)
			loc = w.re.FindStringIndex(s)
		}
	}
	if loc == nil {
		return false
	}
	w.hit(s, loc, path)
	return true
}

func (w *walker) hit(s string, loc []int, path string) {
	w.found++
	w.out = append(w.out, Match{Path: path, Context: around(s, loc[0], loc[1])})
}

// field looks into a field as `"name": value`, and into its name alone.
func (w *walker) field(k string, v any, path string) bool {
	if w.value(v, path) {
		return true
	}
	val := "null"
	switch x := v.(type) {
	case map[string]any:
		val = "{"
	case []any:
		val = "["
	case nil:
	default:
		s, secret := leaf(x)
		if val = s; secret {
			val = encode(Redacted)
		} else if _, text := x.(string); text {
			val = encode(s)
		}
	}
	key := encode(k)
	pair := key + ": " + val
	shown := around(pair, 0, min(len(pair), contextBytes))
	if w.re.MatchString(k) || w.spans && (w.re.MatchString(key) || w.re.MatchString(key+":")) {
		w.found++
		if all := indexes.ReplaceAllString(path, "[]"); !w.listed[all] {
			w.listed[all] = true
			w.names = append(w.names, Match{Path: path, Context: shown, Name: true})
		}
		return false
	}
	if !w.spans {
		return false
	}
	for _, s := range []string{pair, key + ":" + val} {
		if loc := w.re.FindStringIndex(s); loc != nil {
			w.hit(s, loc, path)
			return true
		}
	}
	return false
}

var indexes = regexp.MustCompile(`\[[0-9]+\]`)

// leaf is a value as text with the credentials in it masked, and whether it is one itself.
func leaf(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return maskText(x), SecretValue(x)
	case json.Number:
		return x.String(), false
	case bool:
		return strconv.FormatBool(x), false
	}
	return "", false
}

// nested is JSON kept as the text of a value.
func nested(s string) (any, bool) {
	if !strings.HasPrefix(s, "{") && !strings.HasPrefix(s, "[") {
		return nil, false
	}
	return parseJSON([]byte(s))
}

func encode(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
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
			loc := re.FindStringIndex(v)
			if loc == nil {
				v = k + "=" + v
				loc = re.FindStringIndex(v)
			}
			if loc != nil {
				out = append(out, Match{Path: k, Context: around(v, loc[0], loc[1])})
			}
		}
	}
	return out
}

// Select returns the part of a JSON value at a simple path: $.a.b[2] or $.items[0:3]. It goes into JSON kept as text.
func Select(v any, path string) (any, bool) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$")
	for path != "" {
		if s, text := v.(string); text {
			v, _ = nested(s)
		}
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
