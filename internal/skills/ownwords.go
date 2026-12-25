package skills

import (
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxOwnWords = 400

var (
	ipv4 = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	ipv6 = regexp.MustCompile(`[0-9A-Fa-f:.]*::?[0-9A-Fa-f:.]*`)
)

// ownWords is what a tool wrote about its failure, "<kind>: <words>". An error that carries another one, or names an
// address that is not of the internet, says no more than its kind.
func ownWords(err, kind error) string {
	text := err.Error()
	if !strings.HasPrefix(text, kind.Error()+": ") {
		return kind.Error()
	}
	for e := err; e != kind; { //nolint:errorlint // walks to the very value
		if e = errors.Unwrap(e); e == nil {
			return kind.Error()
		}
	}
	if slices.ContainsFunc(append(ipv4.FindAllString(text, -1), ipv6.FindAllString(text, -1)...), inner) {
		return kind.Error()
	}
	return textcap.Line(text, maxOwnWords)
}

func inner(word string) bool {
	a, err := netip.ParseAddr(word)
	if err != nil {
		a, err = netip.ParseAddr(strings.TrimRight(word, ".:"))
	}
	return err == nil && !dialguard.Public.Allows(a)
}
