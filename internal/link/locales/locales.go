// Package locales says in which order the texts of popcan.app are tried for the language somebody asks for.
package locales

import "strings"

// Fallback is in every text of popcan.app.
const Fallback = "en"

// Of is the asked locale as popcan.app spells it, then with less of it, then English.
func Of(asked string) []string {
	parts := strings.FieldsFunc(asked, func(r rune) bool { return r == '-' || r == '_' })
	if len(parts) == 0 || !letters(parts[0], 2, 3) {
		return []string{Fallback}
	}
	lang, script, region := strings.ToLower(parts[0]), "", ""
	rest := parts[1:]
	if len(rest) > 0 && letters(rest[0], 4, 4) {
		script = strings.ToUpper(rest[0][:1]) + strings.ToLower(rest[0][1:])
		rest = rest[1:]
	}
	if len(rest) > 0 && (letters(rest[0], 2, 2) || digits(rest[0])) {
		region = strings.ToUpper(rest[0])
	}
	if lang == "zh" && script == "" && (region == "HK" || region == "MO" || region == "TW") {
		script = "Hant"
	}
	out := []string{}
	add := func(parts ...string) {
		l := strings.Join(parts, "-")
		if l != Fallback {
			out = append(out, l)
		}
	}
	if script != "" {
		if region != "" {
			add(lang, script, region)
		}
		add(lang, script)
	} else if region != "" {
		add(lang, region)
	}
	if lang != "zh" || script != "Hant" {
		add(lang)
	}
	return append(out, Fallback)
}

// Pick is the first text in that order that has something.
func Pick[T any](texts map[string]T, asked string, has func(T) bool) (T, bool) {
	for _, l := range Of(asked) {
		if v, ok := texts[l]; ok && has(v) {
			return v, true
		}
	}
	var none T
	return none, false
}

func letters(s string, from, to int) bool {
	if len(s) < from || len(s) > to {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func digits(s string) bool {
	return len(s) == 3 && strings.Trim(s, "0123456789") == ""
}
