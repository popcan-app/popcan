package deviceapi

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	// FeatureBrowserSessions says that the phone's browser has one shared session and separate ones by name.
	FeatureBrowserSessions = "browserSessions"

	// SharedBrowser is how the browser itself calls the shared session.
	SharedBrowser = "display_0"

	MaxBrowserSessions = 256
	// MaxSessionsRemoved is how many the phone takes in one call.
	MaxSessionsRemoved = 100
	maxSessionSites    = 2000
	maxSiteName        = 253
)

// BrowserSession is a separate session of the browser, or the shared one with an empty name. Sites are hosts with a cookie.
type BrowserSession struct {
	Name  string        `json:"name"`
	Bytes int64         `json:"bytes"`
	Sites []string      `json:"sites"`
	Pages []SessionPage `json:"pages"`
}

type SessionPage struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Display *int   `json:"display,omitempty"`
}

func ValidSiteName(s string) bool {
	return s != "" && len(s) <= maxSiteName && utf8.ValidString(s) && !hasControl(s) && !strings.ContainsAny(s, " /\\")
}

func (c *Client) BrowserSessions(ctx context.Context) ([]BrowserSession, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "browser.sessions.list", struct{}{}, &raw); err != nil {
		return nil, err
	}
	return DecodeBrowserSessions(raw)
}

// DecodeBrowserSessions leaves out what has no usable name: a session that cannot be named cannot be cleared or removed.
func DecodeBrowserSessions(raw []byte) ([]BrowserSession, error) {
	var in []BrowserSession
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &in) != nil || in == nil {
		return nil, ErrProtocol
	}
	out, seen := []BrowserSession{}, map[string]bool{}
	for _, s := range in {
		if s.Name == SharedBrowser {
			s.Name = ""
		}
		if s.Name != "" && !ValidBrowserSession(s.Name) || seen[s.Name] || len(out) == MaxBrowserSessions {
			continue
		}
		seen[s.Name] = true
		s.Bytes = max(s.Bytes, 0)
		sites := []string{}
		for _, h := range capSlice(s.Sites, maxSessionSites) {
			if h = strings.TrimPrefix(h, "."); ValidSiteName(h) {
				sites = append(sites, h)
			}
		}
		s.Sites = sites
		s.Pages = capSlice(s.Pages, maxWebPages)
		for i := range s.Pages {
			p := &s.Pages[i]
			p.ID, p.URL, p.Title = truncate(p.ID, maxPageID), truncate(p.URL, maxWebURL), truncate(p.Title, maxWebText)
		}
		out = append(out, s)
	}
	return out, nil
}

// ClearBrowserSession signs out of everything in a session, or of one site. An empty name is the shared one.
func (c *Client) ClearBrowserSession(ctx context.Context, name, site string) error {
	if name != "" && !ValidBrowserSession(name) || site != "" && !ValidSiteName(site) {
		return ErrInvalid
	}
	req := map[string]string{"name": name}
	if site != "" {
		req["site"] = site
	}
	return c.Call(ctx, "browser.sessions.clear", req, nil)
}

// RemoveBrowserSessions closes the pages of the sessions, deletes them with their data and answers which are gone.
func (c *Client) RemoveBrowserSessions(ctx context.Context, names []string) ([]string, error) {
	if len(names) == 0 || len(names) > MaxSessionsRemoved {
		return nil, ErrInvalid
	}
	for _, n := range names {
		if !ValidBrowserSession(n) || n == SharedBrowser {
			return nil, ErrInvalid
		}
	}
	var gone []string
	err := c.Call(ctx, "browser.sessions.remove", map[string]any{"names": names}, &gone)
	return capSlice(gone, MaxSessionsRemoved), err
}
