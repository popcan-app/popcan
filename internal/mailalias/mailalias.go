package mailalias

import (
	_ "embed"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

const (
	NamingSite    = "site"
	NamingWords   = "words"
	NamingLetters = "letters"
	MaxDomains    = 10
	maxSlug       = 20
	maxHost       = 253
)

var ErrRandom = errors.New("mailalias: no randomness")

//go:embed words.txt
var wordsTxt string

var wordList = sync.OnceValue(func() []string { return strings.Fields(wordsTxt) })

const (
	letters     = "abcdefghijklmnopqrstuvwxyz"
	suffixChars = "abcdefghijklmnopqrstuvwxyz0123456789"
)

func pick(r io.Reader, n int) (int, error) {
	if n <= 0 || n > 256 {
		return 0, ErrRandom
	}
	limit := 256 - 256%n
	var b [1]byte
	for range 64 {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, ErrRandom
		}
		if int(b[0]) < limit {
			return int(b[0]) % n, nil
		}
	}
	return 0, ErrRandom
}

func randomString(r io.Reader, alphabet string, n int) (string, error) {
	var b strings.Builder
	for range n {
		i, err := pick(r, len(alphabet))
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[i])
	}
	return b.String(), nil
}

func Slug(site string) string {
	if d := SiteDomain(site); d != "" {
		labels := strings.Split(d, ".")
		site = labels[0]
		if len(labels) >= 2 {
			site = labels[len(labels)-2]
			if len(labels) >= 3 && shortSecondLevel(labels) {
				site = labels[len(labels)-3]
			}
		}
	}
	var b strings.Builder
	for _, r := range strings.ToLower(site) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && (r == ' ' || r == '-' || r == '_' || r == '.'):
			if b.Len() >= 3 {
				return trimSlug(b.String())
			}
		}
		if b.Len() >= maxSlug {
			break
		}
	}
	return trimSlug(b.String())
}

func trimSlug(s string) string {
	if len(s) > maxSlug {
		s = s[:maxSlug]
	}
	return s
}

func Local(naming, site string, r io.Reader) (string, error) {
	switch naming {
	case NamingWords:
		w := wordList()
		a, err := pick(r, len(w))
		if err != nil {
			return "", err
		}
		b, err := pick(r, len(w))
		if err != nil {
			return "", err
		}
		n, err := randomString(r, "0123456789", 2)
		if err != nil {
			return "", err
		}
		return w[a] + "." + w[b] + n, nil
	case NamingLetters:
		return randomString(r, letters, 12)
	default:
		suffix, err := randomString(r, suffixChars, 4)
		if err != nil {
			return "", err
		}
		if s := Slug(site); s != "" {
			return s + "." + suffix, nil
		}
		more, err := randomString(r, letters, 6)
		if err != nil {
			return "", err
		}
		return more + "." + suffix, nil
	}
}

func validHost(h string) bool {
	if h == "" || len(h) > maxHost || !strings.Contains(h, ".") || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") || strings.Contains(h, "..") {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return false
	}
	for label := range strings.SplitSeq(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	tld := h[strings.LastIndexByte(h, '.')+1:]
	return tld[0] < '0' || tld[0] > '9'
}

func SiteDomain(site string) string {
	s := strings.ToLower(strings.TrimSpace(site))
	if len(s) > 2*maxHost {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	for {
		rest, ok := strings.CutPrefix(s, "www.")
		if !ok || !validHost(rest) {
			break
		}
		s = rest
	}
	if !validHost(s) {
		return ""
	}
	return s
}

func shortSecondLevel(labels []string) bool {
	n := len(labels)
	if n < 3 || len(labels[n-1]) != 2 {
		return false
	}
	return slices.Contains([]string{"co", "com", "org", "net", "ac", "gov", "edu", "ne", "or"}, labels[n-2])
}

func Registrable(host string) string {
	labels := strings.Split(strings.ToLower(host), ".")
	n := len(labels)
	switch {
	case n < 2:
		return strings.ToLower(host)
	case shortSecondLevel(labels):
		return strings.Join(labels[n-3:], ".")
	default:
		return strings.Join(labels[n-2:], ".")
	}
}

func SameSite(senderDomain, siteDomain string) bool {
	a, b := SiteDomain(senderDomain), SiteDomain(siteDomain)
	if a == "" || b == "" {
		return false
	}
	return Registrable(a) == Registrable(b)
}

func Domain(addr string) string {
	_, after, ok := strings.CutLast(addr, "@")
	if !ok {
		return ""
	}
	return strings.ToLower(after)
}

func ParseDomains(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == ';' }) {
		f = strings.TrimPrefix(f, "@")
		if !validHost(f) || slices.Contains(out, f) {
			continue
		}
		out = append(out, f)
		if len(out) == MaxDomains {
			break
		}
	}
	return out
}

func ValidLocal(local string) bool {
	if local == "" || len(local) > 64 || local[0] == '.' || local[len(local)-1] == '.' || strings.Contains(local, "..") {
		return false
	}
	for i := 0; i < len(local); i++ {
		c := local[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
