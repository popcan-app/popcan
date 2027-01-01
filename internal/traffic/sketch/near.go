package sketch

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const nearEnough = 0.6

var regexpSyntax = regexp.MustCompile(`\\[pP]\{[^}]*\}|\\.|\(\?[^):]*[):]|\[[^\]]*\]|\{[0-9,]*\}`)

// Words are the words somebody looked for with a pattern, without the syntax of regular expressions.
func Words(pattern string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(regexpSyntax.ReplaceAllString(pattern, " "), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if w = strings.ToLower(w); utf8.RuneCountInString(w) >= 3 && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Near says how close a name is to one of the words: 0 is not at all, more than 1 has the word in it.
func Near(words []string, name string) float64 {
	parts := splitWords(name)
	joined := strings.Join(parts, "")
	best := 0.0
	for _, w := range words {
		if joined == "" {
			break
		}
		if strings.Contains(joined, w) {
			best = max(best, 1+float64(len(w))/float64(len(joined)))
			continue
		}
		for _, p := range append(parts, joined) {
			if utf8.RuneCountInString(p) >= 4 && strings.Contains(w, p) {
				best = max(best, float64(1))
			}
			if d := alike(w, p); d >= nearEnough {
				best = max(best, d)
			}
		}
	}
	return best
}

func alike(a, b string) float64 {
	pairs := func(s string) map[[2]rune]int {
		r, out := []rune(s), map[[2]rune]int{}
		for i := 1; i < len(r); i++ {
			out[[2]rune{r[i-1], r[i]}]++
		}
		return out
	}
	x, y := pairs(a), pairs(b)
	same, all := 0, 0
	for p, n := range x {
		same += min(n, y[p])
		all += n
	}
	for _, n := range y {
		all += n
	}
	if all == 0 {
		return 0
	}
	return 2 * float64(same) / float64(all)
}

// Field is a field of a JSON body: its name, a path Select takes, through the first item of every list, and its value in short when it has one.
type Field struct{ Name, Path, Value string }

// Fields lists the fields of a JSON value, each path once and without those that hold credentials.
func Fields(v any) []Field {
	var out []Field
	seen := map[string]bool{}
	steps := 0
	var walk func(v any, path string, depth int)
	walk = func(v any, path string, depth int) {
		if steps++; steps > maxWalk || depth > 64 {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				if SecretKey(k) || SecretValue(k) {
					continue
				}
				p := path + pathKey(k)
				if !seen[p] {
					seen[p] = true
					val, secret := leaf(x[k])
					if secret {
						val = ""
					} else if _, text := x[k].(string); text {
						val = encode(cut(val, sampleRunes))
					}
					out = append(out, Field{k, p, val})
				}
				walk(x[k], p, depth+1)
			}
		case []any:
			for _, e := range x[:min(len(x), arraySample)] {
				walk(e, path+"[0]", depth+1)
			}
		case string:
			if in, ok := nested(x); ok {
				walk(in, path, depth+1)
			}
		}
	}
	walk(v, "$", 0)
	return out
}
