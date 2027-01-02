// Package region has the owner's languages and country, what follows from the country, and how a language finds its code in an app.
package region

import (
	"errors"
	"slices"
	"strings"

	"golang.org/x/text/language"
)

const (
	English      = "en"
	MaxLanguages = 10

	longestTag = 35
)

var ErrInvalid = errors.New("region: not a language or country this knows")

type code struct{ base, script, country string }

func parse(tag string) (code, bool) {
	if len(tag) > longestTag {
		return code{}, false
	}
	t, err := language.Parse(tag)
	if err != nil {
		return code{}, false
	}
	b, script, r := t.Raw()
	switch b.String() {
	case "und", "mul", "mis", "zxx":
		return code{}, false
	case "cmn", "arb":
		if t, err = language.Compose(language.Make(map[string]string{"cmn": "zh", "arb": "ar"}[b.String()]), script, r); err != nil {
			return code{}, false
		}
		b, _, r = t.Raw()
	}
	s, _ := t.Script()
	c := code{base: b.String(), script: s.String()}
	if r.String() != "ZZ" {
		c.country = r.String()
	}
	return c, true
}

// String names the script only where it does not follow from the rest.
func (c code) String() string {
	s := c.base
	if c.country != "" {
		s += "-" + c.country
	}
	if p, ok := parse(s); ok && p.script == c.script {
		return s
	}
	s = c.base + "-" + c.script
	if c.country != "" {
		s += "-" + c.country
	}
	return s
}

// ParseLanguages reads the setting, such as "ru-RU,lt-LT,en-US". The first language is the main one.
func ParseLanguages(value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	tags := strings.SplitN(value, ",", MaxLanguages+1)
	if len(tags) > MaxLanguages {
		return nil, ErrInvalid
	}
	for i, t := range tags {
		if c, ok := parse(t); !ok || c.String() != t || slices.Contains(tags[:i], t) {
			return nil, ErrInvalid
		}
	}
	return tags, nil
}

// CheckLanguages is ParseLanguages for the definition of the setting.
func CheckLanguages(value string) error {
	_, err := ParseLanguages(value)
	return err
}

// Languages are those of the setting, and English while nobody chose.
func Languages(value string) []string {
	if tags, err := ParseLanguages(value); err == nil && len(tags) > 0 {
		return tags
	}
	return []string{English}
}

// Clean makes a value of the setting out of what a browser says: codes in one form, each language once. What is no language is left
// out, and so is "ru" beside "ru-RU".
func Clean(tags []string) []string {
	var codes []code
	for _, t := range tags {
		c, ok := parse(strings.TrimSpace(t))
		if !ok {
			continue
		}
		same := slices.IndexFunc(codes, func(o code) bool {
			return o.base == c.base && o.script == c.script && (o.country == c.country || o.country == "" || c.country == "")
		})
		switch {
		case same < 0:
			codes = append(codes, c)
		case codes[same].country == "":
			codes[same] = c
		}
	}
	out := []string{}
	for _, c := range codes[:min(len(codes), MaxLanguages)] {
		if s := c.String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// The names one language goes by in apps, the best first.
var names = map[string][]string{"nb": {"nb", "no"}, "nn": {"nn", "no"}, "no": {"no", "nb"}, "yue": {"yue", "zh"}}

// Find gives the code of an app, one of accepts as it stands there, for a language of the owner. Of several regional forms it takes
// the one that stands first. It never changes the script, and never Portuguese of Brazil for that of Portugal or back.
func Find(tag string, accepts []string) (string, bool) {
	want, ok := parse(tag)
	if !ok {
		return "", false
	}
	tries, ok := names[want.base]
	if !ok {
		tries = []string{want.base}
	}
	for _, base := range tries {
		best, rank := "", 0
		for _, a := range accepts {
			c, ok := parse(a)
			if !ok || c.base != base || c.script != want.script {
				continue
			}
			r := 1
			switch {
			case c.country == want.country:
				r = 3
			case c.country == "":
				r = 2
			case want.country != "" && otherPortuguese(want, c):
				continue
			}
			if r > rank {
				best, rank = a, r
			}
		}
		if rank > 0 {
			return best, true
		}
	}
	return "", false
}

func otherPortuguese(a, b code) bool {
	return a.base == "pt" && (a.country == "BR") != (b.country == "BR")
}

// FindAll is for papers and pictures, which an app reads in several languages: all that fit in the order of the owner, and English
// when none does.
func FindAll(tags, accepts []string) []string {
	out := []string{}
	for _, t := range tags {
		if a, ok := Find(t, accepts); ok && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		if a, ok := Find(English, accepts); ok {
			out = append(out, a)
		}
	}
	return out
}

// In is the language as it is written in a country, for apps whose dates and numbers follow one code: "en-US" in Lithuania is
// "en-LT". Portuguese stays as it is where the country would make the other one of it.
func In(tag, country string) string {
	c, ok := parse(tag)
	if !ok {
		return ""
	}
	if CheckCountry(country) != nil || country == "" {
		return c.String()
	}
	moved := code{base: c.base, script: c.script, country: country}
	if c.country != "" && otherPortuguese(c, moved) {
		return c.String()
	}
	return moved.String()
}
