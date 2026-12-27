package agenttools

import (
	"context"
	"net/url"
	"strings"
)

const Browser = "org.chromium.chrome"

// Open is what display.launch starts: an app, or an intent with URI as its data, limited
// to Package when given.
type Open struct {
	Package string `json:"package,omitempty"`
	Profile int    `json:"profile,omitempty"`
	URI     string `json:"uri,omitempty"`
	Action  string `json:"action,omitempty"`
	Type    string `json:"type,omitempty"`
	// Session is for a web address in the phone's browser alone.
	Session Session `json:"session,omitzero"`
}

// Target is the app the open lands in: Package, else the browser for a web link, else
// nothing (Android picks).
func (o Open) Target() string {
	if o.Package != "" {
		return o.Package
	}
	if u, err := url.Parse(o.URI); err == nil && (u.Scheme == "https" || u.Scheme == "http") && (o.Action == "" || o.Action == "android.intent.action.VIEW") {
		return Browser
	}
	return ""
}

func (o Open) Valid() bool {
	if !ValidProfile(o.Profile) {
		return false
	}
	if o.Package != "" && !ValidPackage(o.Package) {
		return false
	}
	if o.Session.Name != "" && (o.Target() != Browser || !ValidNavigateURL(o.URI) || o.Type != "" || o.Profile != 0) {
		return false
	}
	if o.URI == "" {
		return o.Package != "" && o.Action == "" && o.Type == ""
	}
	u, err := url.Parse(o.URI)
	if err != nil || u.Scheme == "" || len(o.URI) > 2048 || strings.ContainsFunc(o.URI, func(r rune) bool { return r < 0x21 || r == 0x7f }) {
		return false
	}
	return token(o.Action, 200, "._") && token(o.Type, 127, "/.+-*")
}

func token(s string, maxLen int, extra string) bool {
	if len(s) > maxLen {
		return false
	}
	return !strings.ContainsFunc(s, func(c rune) bool {
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		return !alnum && !strings.ContainsRune(extra, c)
	})
}

// Switcher moves a work's display between apps and pastes through the device's one
// clipboard. Every call needs the work's lease on the device.
type Switcher interface {
	TopApp(ctx context.Context, display int) (string, error)
	Open(ctx context.Context, display int, o Open) error
	// Paste puts text on the clipboard marked sensitive, pastes it into the focused field
	// and clears the clipboard again.
	Paste(ctx context.Context, display int, text string) error
	// Atomic starts (on) or ends a section a preemption of the lease waits for.
	Atomic(ctx context.Context, on bool) error
}
