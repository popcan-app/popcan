package msgscan

import (
	"regexp"
	"strconv"
	"strings"
)

// maxHidden is more numbers than one part of a text can hold.
const maxHidden = maxScan / 4

var address = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]{0,30}://|www\.)[^\s<>"']+|(?:[a-z0-9-]{1,63}\.)+[a-z]{2,24}(?::\d{1,5})?[/?][^\s<>"']+`)

// Hide takes one-time codes and the addresses of links out of a text for somebody who may read it but not use them. code is
// what was found in it already. wide hides every number that may be a code, and not only code. It says whether a code went.
func Hide(text, code string, wide bool) (string, bool) {
	found := false
	if code != "" {
		_, found = hideCode(text, code)
	}
	// Links go first: a note put inside an address would cut it in two and leave its end to be read.
	text = HideLinks(text)
	if code != "" {
		text, _ = hideCode(text, code)
	}
	if wide {
		var b strings.Builder
		for text != "" {
			part := head(text)
			text = text[len(part):]
			for range maxHidden {
				next, cut := hideCode(part, Suspect(part))
				if !cut {
					break
				}
				part, found = next, true
			}
			b.WriteString(part)
		}
		text = b.String()
	}
	return text, found
}

func hideCode(text, code string) (string, bool) {
	n := len(strings.NewReplacer(" ", "", "-", "").Replace(code))
	if n == 0 {
		return text, false
	}
	next := Cut(text, code, "<code "+strconv.Itoa(n)+">")
	return next, next != text
}

// head is the beginning of a text as far as one scan reads, up to the end of a line or a word.
func head(text string) string {
	if len(text) <= maxScan {
		return text
	}
	for _, sep := range []string{"\n", " "} {
		if i := strings.LastIndex(text[:maxScan], sep); i >= 0 {
			return text[:i+1]
		}
	}
	return strings.ToValidUTF8(text[:maxScan], "")
}

// HideLinks leaves only the site of every address in a text.
func HideLinks(text string) string {
	return address.ReplaceAllStringFunc(text, func(a string) string {
		if strings.Contains(a, "://") {
			if m := MaskURL(a); m != "" {
				return m
			}
			return "<link>"
		}
		host, _, more := strings.Cut(a, "/")
		if host, _, _ = strings.Cut(host, "?"); more || strings.Contains(a, "?") {
			return host + "/…"
		}
		return a
	})
}
