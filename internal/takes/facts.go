package takes

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxSums    = 200
	maxSumSize = 9 // digits
)

var amount = regexp.MustCompile(`^-?\d+(?:[.,]\d+)?$`)

// facts are what the numbers of a run have to do with each other. A list with its total keeps one, or the code notices.
type facts struct {
	counts map[int]bool // lengths of lists, alone and of all lists with one name
	single map[string]bool
	sums   []sum
	byName map[string]int
}

type sum struct {
	of    []string // digits
	total int64
	parts int // digits after the point
}

func (f *facts) learn(raw json.RawMessage) {
	if v, ok := decode(raw); ok {
		f.walk(v, "", 0)
	}
}

func (f *facts) walk(v any, key string, depth int) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			f.walk(x, k, depth)
		}
	case []any:
		f.counts[len(v)] = true
		f.byName[key] += len(v)
		f.column(v)
		fields := map[string][]any{}
		for _, x := range v {
			if m, ok := x.(map[string]any); ok {
				for k, y := range m {
					fields[k] = append(fields[k], y)
				}
			}
			f.walk(x, key, depth)
		}
		for _, k := range sortedKeysOf(fields) {
			if len(fields[k]) == len(v) {
				f.column(fields[k])
			}
		}
	case json.Number:
		f.single[v.String()] = true
	case string:
		if amount.MatchString(v) {
			f.single[strings.Replace(v, ",", ".", 1)] = true
			return
		}
		if depth > maxInside {
			return
		}
		if x, ok := inJSON(v); ok {
			f.walk(x, key, depth+1)
			return
		}
		for _, p := range pieces(v) {
			if x, ok := decode(p.json); ok {
				f.walk(x, key, depth+1)
			}
		}
	}
}

func (f *facts) column(list []any) {
	if len(list) < 2 || len(f.sums) >= maxSums {
		return
	}
	s := sum{parts: -1}
	for _, v := range list {
		text, ok := v.(string)
		if n, number := v.(json.Number); number {
			text, ok = n.String(), true
		}
		if !ok || !amount.MatchString(text) || text[0] == '-' {
			return
		}
		_, after, _ := strings.Cut(strings.Replace(text, ",", ".", 1), ".")
		digits := digitsOf(text)
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || len(digits) > maxSumSize || s.parts >= 0 && s.parts != len(after) {
			return
		}
		s.parts = len(after)
		s.of = append(s.of, digits)
		s.total += n
	}
	f.sums = append(f.sums, s)
}

func sortedKeysOf(m map[string][]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func written(n int64, parts int) string {
	s := strconv.FormatInt(n, 10)
	if parts == 0 {
		return s
	}
	for len(s) <= parts {
		s = "0" + s
	}
	return s[:len(s)-parts] + "." + s[len(s)-parts:]
}

// relate chooses stand-ins for lists whose sum is in the run, too, so that they add up again.
func (c *Cleaner) relate(t Take) {
	f := facts{counts: map[int]bool{}, single: map[string]bool{}, byName: map[string]int{}}
	for _, call := range t.Calls {
		f.learn(call.Result)
	}
	for _, n := range f.byName {
		f.counts[n] = true
	}
	c.counts = f.counts
	slices.SortStableFunc(f.sums, func(a, b sum) int { return int(min(max(a.total-b.total, -1), 1)) })
	for _, s := range f.sums {
		total := written(s.total, s.parts)
		if !f.single[total] || slices.Contains(s.of, digitsOf(total)) {
			continue
		}
		c.addUp(s, digitsOf(total))
	}
}

func (c *Cleaner) addUp(s sum, total string) {
	if c.fixed(total, s.parts) || c.words.nums[total] != "" {
		return
	}
	for range maxTries {
		chosen, n := map[string]string{}, int64(0)
		for _, d := range s.of {
			to := chosen[d]
			switch {
			case to != "":
			case c.fixed(d, s.parts):
				to = d
			case c.words.nums[d] != "":
				to = c.words.nums[d]
			default:
				to = c.words.another(d)
				chosen[d] = to
			}
			v, _ := strconv.ParseInt(to, 10, 64)
			n += v
		}
		to := digitsOf(written(n, s.parts))
		if len(to) != len(total) || to == total {
			continue
		}
		chosen[total] = to
		for from, to := range chosen {
			c.words.nums[from], c.words.taken[to] = to, true
		}
		return
	}
}

// fixed says whether number leaves these digits as they are.
func (c *Cleaner) fixed(digits string, parts int) bool {
	return c.said.numbers[digits] || c.keep.numbers[digits] || parts == 0 && (len(digits) <= 2 || c.counted(digits))
}

// counted says whether a number is the length of a list of the run, which anybody can count in the take.
func (c *Cleaner) counted(digits string) bool {
	n, err := strconv.Atoi(digits)
	return err == nil && len(digits) < maxSumSize && c.counts[n]
}
