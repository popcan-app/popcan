package settings

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var ReleaseKeys = []string{"ctrlBracket", "ctrlBackquote", "ctrlPeriod"}

const maxPackages = 200

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func packageList(v string) error {
	n := 0
	for p := range strings.SplitSeq(v, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if n++; n > maxPackages || len(p) > 255 || !packageName.MatchString(p) {
			return errors.New("not a list of package names")
		}
	}
	return nil
}

var modifiers = []string{"Ctrl", "Alt", "Shift", "Meta"}

// shortcut is empty (off) or modifiers in this order and one letter or digit: "Alt+Shift+B". Shift alone is not
// enough, since it only types a capital.
func shortcut(v string) error {
	if v == "" {
		return nil
	}
	parts := strings.Split(v, "+")
	key, mods := parts[len(parts)-1], parts[:len(parts)-1]
	next, strong := 0, false
	for _, m := range mods {
		i := slices.Index(modifiers, m)
		if i < next {
			return errors.New("not a shortcut")
		}
		next, strong = i+1, strong || m != "Shift"
	}
	if !strong || len(key) != 1 || !(key[0] >= 'A' && key[0] <= 'Z' || key[0] >= '0' && key[0] <= '9') {
		return errors.New("not a shortcut")
	}
	return nil
}

func voiceEndpoint(v string) error {
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(v, " \t\r\n") {
		return errors.New("not an http or https base address")
	}
	return nil
}

func oneLine(v string) error {
	if strings.ContainsFunc(v, unicode.IsControl) {
		return errors.New("not one line")
	}
	return nil
}

func modelName(v string) error {
	if len(v) > 200 || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return errors.New("not a model name")
	}
	return nil
}
