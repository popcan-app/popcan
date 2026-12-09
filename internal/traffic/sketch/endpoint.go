package sketch

import (
	"net/url"
	"slices"
	"strings"
)

// Endpoint is the key flows of one call share: method, host and path template, with
// the query's keys but not its values.
func Endpoint(method, host, rawURL string) string {
	path, keys := "/", []string(nil)
	if u, err := url.Parse(rawURL); err == nil {
		if u.Host != "" {
			host = u.Host
		}
		if u.Path != "" {
			path = u.Path
		}
		for k := range u.Query() {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	if len(keys) > 8 {
		keys = append(keys[:8], "…")
	}
	q := ""
	if len(keys) > 0 {
		q = "?" + strings.Join(keys, "&")
	}
	return strings.TrimSpace(method + " " + host + Template(path) + q)
}

// Template replaces path segments that look like ids with {id}.
func Template(path string) string {
	segs := strings.Split(path, "/")
	if len(segs) > 24 {
		segs = append(segs[:24], "…")
	}
	for i, s := range segs {
		if idLike(s) {
			segs[i] = "{id}"
		}
	}
	return strings.Join(segs, "/")
}

func idLike(s string) bool {
	if s == "" {
		return false
	}
	if allOf(s, isDigit) || uuidLike(s) || len(s) >= 8 && allOf(s, isHex) && strings.ContainsFunc(s, isDigit) {
		return true
	}
	return len(s) >= 20 && allOf(s, func(r rune) bool { return isAlnum(r) || r == '-' || r == '_' || r == '=' }) && strings.ContainsFunc(s, isDigit)
}

func uuidLike(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
		} else if !isHex(r) {
			return false
		}
	}
	return true
}

func allOf(s string, f func(rune) bool) bool {
	for _, r := range s {
		if !f(r) {
			return false
		}
	}
	return true
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
func isHex(r rune) bool   { return isDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F' }
func isAlnum(r rune) bool { return isDigit(r) || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }
