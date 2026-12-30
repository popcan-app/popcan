package shelf

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// FactsFile is what is known of the makers of the apps and of the pictures of the list. scripts/shelf writes it.
	FactsFile = "facts.json"

	maxName = 80
	// picturesAt is the one address pictures come from, always below a repository at a commit.
	picturesAt = "https://raw.githubusercontent.com/"
)

// Facts are who makes an app and where, as the public list or the maker says it. What is not known is empty.
type Facts struct {
	Maker string `json:"maker,omitempty"`
	// Packager wrote the file of the list.
	Packager string `json:"packager,omitempty"`
	Site     string `json:"site,omitempty"`
	Code     string `json:"code,omitempty"`
	Docs     string `json:"docs,omitempty"`
	Support  string `json:"support,omitempty"`
	// Licence was read at LicenceAt on the day LicenceRead.
	Licence     string    `json:"licence,omitempty"`
	LicenceAt   string    `json:"licenceAt,omitempty"`
	LicenceRead string    `json:"licenceRead,omitempty"`
	Pictures    []Picture `json:"pictures,omitempty"`
}

// Picture is one of the maker's or the list's, which is not here but fetched when somebody looks at the app. From is its
// path below the list or a whole address. Sum is that of the file there.
type Picture struct {
	From   string `json:"from"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Sum    string `json:"sum"`
}

var pinned = regexp.MustCompile(`^/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/[0-9a-f]{40}/.+$`)

// PlainName says whether the words of a stranger can stand on a page as a name.
func PlainName(s string) bool {
	return len(s) <= maxName && s == strings.TrimSpace(s) && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsPrint(r) || unicode.Is(unicode.Bidi_Control, r)
	})
}

// PlainLink says whether an address of a stranger can stand on a page as a link.
func PlainLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && len(s) <= maxText && u.Scheme == "https" && strings.Contains(u.Hostname(), ".") && u.Port() == "" && u.User == nil && PlainName(u.Host) &&
		!strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune("\"'<>\\`", r) })
}

func (f Facts) ok(src Source) bool {
	for _, at := range []string{f.Site, f.Code, f.Docs, f.Support, f.LicenceAt} {
		if at != "" && !PlainLink(at) {
			return false
		}
	}
	if (f.Licence == "") != (f.LicenceAt == "") || (f.Licence == "") != (f.LicenceRead == "") || len(f.Licence) > maxLicence || len(f.Pictures) > MaxPictures {
		return false
	}
	if _, err := time.Parse(time.DateOnly, f.LicenceRead); f.LicenceRead != "" && err != nil {
		return false
	}
	for _, p := range f.Pictures {
		if p.Address(src) == "" || p.Width < 1 || p.Height < 1 || !sumForm.MatchString(p.Sum) {
			return false
		}
	}
	return PlainName(f.Maker) && PlainName(f.Packager) && PlainName(f.Licence)
}

// Address is where the file is, empty when that is not a file of a repository at a commit.
func (p Picture) Address(src Source) string {
	at := p.From
	if !strings.HasPrefix(at, "https:") {
		at = src.Files + (&url.URL{Path: at}).EscapedPath()
	}
	u, err := url.Parse(at)
	if err != nil || !strings.HasPrefix(at, picturesAt) || u.RawQuery != "" || u.Fragment != "" || path.Clean(u.Path) != u.Path || !pinned.MatchString(u.Path) {
		return ""
	}
	return at
}

// Facts are empty for an app nobody wrote about.
func (s *Shelf) Facts(app string) Facts { return s.facts[app] }

func (s *Shelf) loadFacts() error {
	for name, f := range s.facts {
		_, checked := s.App(name)
		_, offered := s.OfferedApp(name)
		if !checked && !offered || !f.ok(s.more.Source) {
			return bad(FactsFile + ": " + name)
		}
	}
	return nil
}

// Ships says whether a file is one the shop offers, by its bytes alone.
func (s *Shelf) Ships(compose string) bool {
	if _, _, ok := s.Of(compose); ok {
		return true
	}
	sum := Sum(compose)
	for _, o := range s.more.Apps {
		if o.Why == "" && o.Sum == sum {
			return true
		}
	}
	return false
}
