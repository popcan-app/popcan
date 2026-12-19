package settings

import (
	"errors"
	"regexp"
	"slices"
	"strings"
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
	if strong && len(key) == 1 && (key[0] >= 'A' && key[0] <= 'Z' || key[0] >= '0' && key[0] <= '9') {
		return nil
	}
	return errors.New("not a shortcut")
}

var (
	imagePattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:@-]{0,254}$`)
	connectionPattern = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	voicePattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
)

func imageRef(v string) error {
	if !imagePattern.MatchString(v) || strings.Contains(v, "..") {
		return errors.New("not an image reference")
	}
	return nil
}

func connectionID(v string) error {
	if v != "" && !connectionPattern.MatchString(v) {
		return errors.New("not a connection id")
	}
	return nil
}

// voiceName is what the router lets through to a speech model: letters, digits, '-' and '_'.
func voiceName(v string) error {
	if v != "" && !voicePattern.MatchString(v) {
		return errors.New("not a voice name")
	}
	return nil
}
