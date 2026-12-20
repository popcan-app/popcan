package widgetdef

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	pagePrefix = "open:page:"
	// MaxLinkParams is how many params a link to a page carries.
	MaxLinkParams = 8
	// MaxLinkBytes bounds a whole link: a slug, a page name and eight params fit.
	MaxLinkBytes = 1024
	// MaxParamChoices is how many values a page lists for one param.
	MaxParamChoices = 32
)

var (
	ErrLink = errors.New("invalid link")

	pageNameRe   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)
	paramKeyRe   = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,31}$`)
	paramValueRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// LinkError says what is wrong with a link without repeating it.
type LinkError struct{ Hint string }

func (e *LinkError) Error() string { return ErrLink.Error() + ": " + e.Hint }

func (e *LinkError) Unwrap() error { return ErrLink }

func linkErr(hint string) error { return &LinkError{Hint: hint} }

// Param is one key and value a page is opened with.
type Param struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Link is where an open: action leads: a page of the panel, or a page of a skill or module with its params.
type Link struct {
	// Route is the page of the panel, like /wallet; empty for a module's page.
	Route  string
	Module string
	Page   string
	// Params are sorted by key, each key once.
	Params []Param
}

// IsPage says whether the link names a module's page rather than a page of the panel.
func (l Link) IsPage() bool { return l.Route == "" }

// Query is the params as k=v&k=v, sorted by key.
func (l Link) Query() string {
	parts := make([]string, len(l.Params))
	for i, p := range l.Params {
		parts[i] = p.Key + "=" + p.Value
	}
	return strings.Join(parts, "&")
}

// Values is the params by key.
func (l Link) Values() map[string]string {
	out := make(map[string]string, len(l.Params))
	for _, p := range l.Params {
		out[p.Key] = p.Value
	}
	return out
}

// Path is the path of the panel the link opens. The page keeps the name the link gives it.
func (l Link) Path() string {
	if !l.IsPage() {
		return l.Route
	}
	return PagePath(l.Module, l.Page, l.Query())
}

// PagePath is the panel's path of a page of a skill, with its params as a query when there are some.
func PagePath(module, page, query string) string {
	p := "/pages/" + module + "/" + page
	if query != "" {
		p += "?" + query
	}
	return p
}

// String is the action as it is stored.
func (l Link) String() string {
	if !l.IsPage() {
		return openPrefix + l.Route
	}
	s := pagePrefix + l.Module + "/" + l.Page
	if q := l.Query(); q != "" {
		s += "?" + q
	}
	return s
}

// ParseLink reads an open: action: open:/<page of the panel>, or open:page:<module>/<page>?k=v&k=v with at most 8
// params, keys sorted and each once. It is the one reader of links, for taps, the resolve API and the panel's checks.
func ParseLink(action string) (Link, error) {
	if len(action) > MaxLinkBytes {
		return Link{}, linkErr("a link takes at most 1024 characters")
	}
	if rest, ok := strings.CutPrefix(action, pagePrefix); ok {
		return parsePage(rest)
	}
	route, ok := strings.CutPrefix(action, openPrefix)
	if !ok {
		return Link{}, linkErr("a link starts with open:")
	}
	if !slices.Contains(Pages, route) {
		return Link{}, linkErr("expected open: with one of " + strings.Join(Pages, ", ") + ", or open:page:<module>/<page>")
	}
	return Link{Route: route}, nil
}

func parsePage(rest string) (Link, error) {
	where, query, asks := strings.Cut(rest, "?")
	module, page, ok := strings.Cut(where, "/")
	switch {
	case !ok:
		return Link{}, linkErr("expected open:page:<module>/<page>")
	case !ValidSlug(module):
		return Link{}, linkErr("the module is a slug: lowercase letters, digits and dashes, starting with a letter")
	case !pageNameRe.MatchString(page):
		return Link{}, linkErr("the page is 1 to 64 letters, digits, dashes and underscores")
	}
	l := Link{Module: module, Page: page}
	if !asks {
		return l, nil
	}
	if query == "" {
		return Link{}, linkErr("a ? is followed by params as k=v")
	}
	for pair := range strings.SplitSeq(query, "&") {
		if len(l.Params) == MaxLinkParams {
			return Link{}, linkErr("a link takes at most 8 params")
		}
		k, v, ok := strings.Cut(pair, "=")
		switch {
		case !ok || !paramKeyRe.MatchString(k):
			return Link{}, linkErr("a param is k=v with a key of a letter a-z and up to 31 letters, digits and underscores")
		case !paramValueRe.MatchString(v):
			return Link{}, linkErr("a param's value is 1 to 64 letters, digits, dots, dashes and underscores")
		case len(l.Params) > 0 && l.Params[len(l.Params)-1].Key >= k:
			return Link{}, linkErr("params are sorted by key and each key comes once")
		}
		l.Params = append(l.Params, Param{Key: k, Value: v})
	}
	return l, nil
}

// CheckParams says whether a page that declares these params takes the link's.
func CheckParams(d scripthost.PageParams, l Link) error {
	for _, p := range l.Params {
		spec, ok := d[p.Key]
		if !ok {
			return linkErr("the page declares no param " + p.Key)
		}
		if !spec.Any && !slices.Contains(spec.Values, p.Value) {
			return linkErr("the page takes " + p.Key + " as one of " + strings.Join(spec.Values, ", "))
		}
	}
	return nil
}

// ValidParams says whether a page's declaration of params is well formed.
func ValidParams(d scripthost.PageParams) error {
	if len(d) > MaxLinkParams {
		return linkErr("a page declares at most 8 params")
	}
	for k, spec := range d {
		if !paramKeyRe.MatchString(k) {
			return linkErr("a param's name is a letter a-z and up to 31 letters, digits and underscores")
		}
		if spec.Any {
			continue
		}
		if len(spec.Values) == 0 || len(spec.Values) > MaxParamChoices {
			return linkErr(`a param is "text" or a list of 1 to 32 values`)
		}
		for _, v := range spec.Values {
			if !paramValueRe.MatchString(v) {
				return linkErr("a param's values are 1 to 64 letters, digits, dots, dashes and underscores")
			}
		}
	}
	return nil
}

// ValidPageName says whether a page may be named so in a link.
func ValidPageName(s string) bool { return pageNameRe.MatchString(s) }
