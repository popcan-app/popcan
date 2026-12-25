package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	// MaxPageSource is the largest file of a page.
	MaxPageSource = 512 << 10

	maxPageMeta  = 64 << 10
	maxPageNames = 200
)

// ErrPage is a page the bundler refused; its text says why, with the line and column.
var ErrPage = errors.New("runner: the page cannot be built")

var pageName = regexp.MustCompile(`^[\p{L}\p{Nl}$_][\p{L}\p{Nl}\p{Mn}\p{Mc}\p{Nd}\p{Pc}$]{0,99}$`)

// Page is one React file with server functions, cut in two. Browser is what every visitor may read; Server is
// source for the runner and leaves this server never.
type Page struct {
	Browser   string                     `json:"browser"`
	Server    string                     `json:"server"`
	Meta      json.RawMessage            `json:"meta"`
	Functions []string                   `json:"functions"`
	Bookings  map[string]json.RawMessage `json:"bookings"`
	// Packages are the npm packages the page pins. Without exactly these no page is built, and Browser is empty.
	Packages map[string]string `json:"packages"`
	// Shared names values that both halves hold, so visitors can read something the server uses.
	Shared []string `json:"shared"`
}

type pageRequest struct {
	Version  int               `json:"version"`
	Op       string            `json:"op"`
	Source   string            `json:"source"`
	Packages map[string]string `json:"packages,omitempty"`
	Files    map[string]string `json:"files"`
}

// BuildPage has the supervisor split a page and bundle its browser half with the files of React
// and of packages (node_modules/<name>/…). Nothing of the page or of a package runs there. When the page pins other
// packages, the answer has no Browser and names them.
func (h *Host) BuildPage(ctx context.Context, source string, packages map[string]string, files map[string][]byte) (Page, error) {
	if len(source) > MaxPageSource {
		return Page{}, fmt.Errorf("%w: the page is larger than 512 KiB", scripthost.ErrTooLarge)
	}
	ans, err := h.bundleSession(ctx, pageRequest{Version: bundleVersion, Op: "page", Source: source, Packages: packages, Files: encoded(files)})
	if err != nil {
		return Page{}, err
	}
	return pageOf(ans, packages)
}

func pageOf(ans bundleAnswer, sent map[string]string) (Page, error) {
	switch {
	case ans.Kind != kindDone:
		return Page{}, scripthost.ErrPanic
	case ans.Err != nil:
		return Page{}, refusedBundle(ans.Err, ErrPage)
	case ans.Value == nil || ans.Value.Server == "" || (ans.Value.Browser == "") != !maps.Equal(ans.Value.Packages, sent):
		return Page{}, scripthost.ErrPanic
	}
	p := ans.Value.Page
	size := len(p.Meta)
	for name, version := range p.Packages {
		size += len(name) + len(version)
	}
	for name, options := range p.Bookings {
		if !pageName.MatchString(name) {
			return Page{}, scripthost.ErrPanic
		}
		size += len(name) + len(options)
	}
	for _, name := range append(append([]string{}, p.Functions...), p.Shared...) {
		if !pageName.MatchString(name) {
			return Page{}, scripthost.ErrPanic
		}
	}
	if len(p.Browser) > MaxBundleCode || len(p.Server) > 2*MaxPageSource || size > maxPageMeta || len(p.Functions)+len(p.Shared) > maxPageNames {
		return Page{}, fmt.Errorf("%w: the page is too large", scripthost.ErrTooLarge)
	}
	return p, nil
}
