package skills

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxOwnWords = 400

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
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !strings.ContainsRune("0123456789abcdefABCDEF.:", r) }) {
		if inner(strings.TrimRight(w, ".:")) {
			return kind.Error()
		}
	}
	return textcap.Line(text, maxOwnWords)
}

func inner(word string) bool {
	a, err := netip.ParseAddr(word)
	if err != nil {
		ap, perr := netip.ParseAddrPort(word)
		if perr != nil {
			return false
		}
		a = ap.Addr()
	}
	return !dialguard.Public.Allows(a)
}
