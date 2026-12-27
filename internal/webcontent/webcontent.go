package webcontent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/deviceerr"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	DefaultBytes = 256 << 10
	MaxBytes     = 1 << 20
	MaxItems     = 500
	MaxForms     = 100
	maxTitle     = 300
	maxURL       = 2048
	maxLine      = 500
	maxOptions   = 100
)

var formats = map[string]string{"markdown": "markdown", "text": "text", "html": "html-clean", "links": "links", "images": "images", "forms": "forms"}

type Doer interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
}

type Service struct {
	d        Doer
	OpenWait time.Duration
	poll     time.Duration

	// turn is held while a page of a separate session is opened, so that two calls do not open two.
	turn chan struct{}

	mu sync.Mutex
	// last is the page of each display that was navigated or opened last.
	last map[int]string
}

func New(d Doer) *Service {
	return &Service{d: d, OpenWait: openWait, poll: openPoll, turn: make(chan struct{}, 1), last: map[int]string{}}
}

func (s *Service) do(ctx context.Context, f func(*deviceapi.Client) error) error {
	err := s.d.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has("web") {
			return fmt.Errorf("%w: this phone reads no pages (its image has no web feature)", agenttools.ErrUnsupported)
		}
		return f(c)
	})
	if errors.Is(err, devices.ErrNotFound) || errors.Is(err, fleet.ErrNotRunning) {
		return fmt.Errorf("%w: the phone is not running; device_status shows its state", agenttools.ErrNotFound)
	}
	return deviceerr.Map(err)
}

func noPage(display int) error {
	return fmt.Errorf("%w: no Chromium page or WebView is open on display %d; web_navigate with a URL opens Chromium there", agenttools.ErrNotFound, display)
}

func pageGone(page string, err error) error {
	if err = deviceerr.Map(err); errors.Is(err, agenttools.ErrNotFound) && err.Error() == agenttools.ErrNotFound.Error() {
		return fmt.Errorf("%w: page %q is no longer open; web_pages lists the open pages", agenttools.ErrNotFound, page)
	}
	return err
}

func (s *Service) Pages(ctx context.Context, display *int) ([]agenttools.WebPage, error) {
	out := []agenttools.WebPage{}
	err := s.do(ctx, func(c *deviceapi.Client) error {
		ps, err := c.WebPages(ctx, display)
		if err != nil {
			return err
		}
		for _, p := range ps.Pages {
			out = append(out, toPage(p))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func toPage(p deviceapi.WebPage) agenttools.WebPage {
	kind := p.Kind
	if kind != "chromium" && kind != "webview" {
		kind = "unknown"
	}
	w := agenttools.WebPage{
		ID: p.Page, Kind: kind, Title: line(p.Title, maxTitle), URL: line(p.URL, maxURL), Package: line(p.Package, 255),
		Session: session(p), Visible: p.Visible != nil && *p.Visible,
	}
	switch {
	case p.Display != nil:
		d := *p.Display
		w.Display = &d
	case len(p.Displays) > 0:
		d := p.Displays[0]
		w.Display = &d
	}
	return w
}

func session(p deviceapi.WebPage) string {
	if p.Session == deviceapi.SharedBrowser {
		return ""
	}
	return line(p.Session, agenttools.MaxSessionName)
}

func (s *Service) went(display int, page string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last[display] = page
}

// pick answers the page a call without one means: what the display shows, and among pages that the phone cannot tell apart
// the one navigated last.
func (s *Service) pick(ctx context.Context, c *deviceapi.Client, display int, page string) (string, error) {
	if page != "" {
		if !deviceapi.ValidPageID(page) {
			return "", agenttools.ErrInvalid
		}
		return page, nil
	}
	ps, err := c.WebPages(ctx, &display)
	if err != nil {
		return "", err
	}
	if len(ps.Pages) == 0 {
		return "", noPage(display)
	}
	s.mu.Lock()
	last := s.last[display]
	s.mu.Unlock()
	shown := slices.DeleteFunc(slices.Clone(ps.Pages), func(p deviceapi.WebPage) bool { return p.Visible == nil || !*p.Visible })
	if len(shown) == 0 {
		shown = ps.Pages
	}
	if slices.ContainsFunc(shown, func(p deviceapi.WebPage) bool { return p.Page == last }) {
		return last, nil
	}
	return shown[0].Page, nil
}

func (s *Service) Page(ctx context.Context, display int, opts agenttools.PageOptions) (agenttools.Page, error) {
	if opts.Format == "" {
		opts.Format = "markdown"
	}
	wire, ok := formats[opts.Format]
	if !ok || (opts.Page != "" && !deviceapi.ValidPageID(opts.Page)) {
		return agenttools.Page{}, agenttools.ErrInvalid
	}
	limit := opts.MaxBytes
	if limit <= 0 {
		limit = DefaultBytes
	}
	limit = min(limit, MaxBytes)
	var out agenttools.Page
	err := s.do(ctx, func(c *deviceapi.Client) error {
		page, err := s.pick(ctx, c, display, opts.Page)
		if err != nil {
			return err
		}
		out.ID = page
		return pageGone(page, read(ctx, c, page, wire, limit, opts, &out))
	})
	if err != nil {
		return agenttools.Page{}, err
	}
	return out, nil
}

func read(ctx context.Context, c *deviceapi.Client, page, wire string, limit int, opts agenttools.PageOptions, out *agenttools.Page) error {
	switch wire {
	case "forms":
		f, err := c.WebForms(ctx, page, MaxForms)
		if err != nil {
			return err
		}
		out.URL, out.Title, out.Truncated = line(f.URL, maxURL), line(f.Title, maxTitle), f.Truncated
		out.Forms = toForms(f.Forms)
		return nil
	case "links", "images":
		snap, err := c.WebSnapshot(ctx, deviceapi.WebSnapshotRequest{Page: page, Format: wire, Max: MaxItems, MaxBytes: limit})
		if err != nil {
			return err
		}
		out.URL, out.Title, out.Truncated = line(snap.URL, maxURL), line(snap.Title, maxTitle), snap.Truncated
		out.Links, out.Images = toLinks(snap.Links), toImages(snap.Images)
		out.Truncated = out.Truncated || len(snap.Links) > MaxItems || len(snap.Images) > MaxItems
		return nil
	}
	req := deviceapi.WebSnapshotRequest{Page: page, Format: wire, MaxBytes: limit}
	if wire != "html-clean" {
		main := !opts.Full
		req.Main = &main
	}
	snap, err := c.WebSnapshot(ctx, req)
	if err != nil {
		return err
	}
	out.URL, out.Title, out.Truncated = line(snap.URL, maxURL), line(snap.Title, maxTitle), snap.Truncated
	body, cut := Content(snap.Content, limit)
	out.Truncated = out.Truncated || cut
	switch wire {
	case "markdown":
		out.Markdown = body
	case "text":
		out.Text = body
	default:
		out.HTML = body
	}
	return nil
}

func (s *Service) Navigate(ctx context.Context, display int, page, url string) (agenttools.Navigation, error) {
	if !agenttools.ValidNavigateURL(url) || (page != "" && !deviceapi.ValidPageID(page)) {
		return agenttools.Navigation{}, agenttools.ErrInvalid
	}
	var out agenttools.Navigation
	gone := ""
	err := s.do(ctx, func(c *deviceapi.Client) error {
		target, err := s.pick(ctx, c, display, page)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := c.WebNavigate(ctx, target, url, true)
		if err != nil && ctx.Err() != nil {
			// The phone answers in order, so this connection would keep the next caller waiting for the page.
			_ = c.Close()
			gone = target
		}
		if err != nil {
			return pageGone(target, err)
		}
		s.went(display, target)
		out = agenttools.Navigation{ID: target, URL: line(n.URL, maxURL), Loaded: n.Loaded}
		return nil
	})
	if gone != "" {
		s.stop(ctx, gone)
	}
	if err != nil {
		return agenttools.Navigation{}, err
	}
	return out, nil
}

// stop ends the load of a page nobody waits for any more. The phone has no call for it, so the page goes to an empty one.
func (s *Service) stop(ctx context.Context, page string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWait)
	defer cancel()
	_ = s.do(ctx, func(c *deviceapi.Client) error {
		_, err := c.WebNavigate(ctx, page, "about:blank", false)
		if err != nil && ctx.Err() != nil {
			_ = c.Close()
		}
		return err
	})
}

// OpenBrowser opens a page of the session that the phone knows by this name, or answers the one it has on the display.
func (s *Service) OpenBrowser(ctx context.Context, display int, want agenttools.Session) (string, bool, error) {
	if want.Name != "" {
		if !deviceapi.ValidBrowserSession(want.Name) {
			return "", false, agenttools.ErrInvalid
		}
		select {
		case s.turn <- struct{}{}:
			defer func() { <-s.turn }()
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}
	var page string
	var opened bool
	err := s.do(ctx, func(c *deviceapi.Client) error {
		var err error
		if want.Name != "" && !c.Hello().Has(deviceapi.FeatureBrowserSessions) {
			return errNoSessions
		}
		if page, opened, err = s.open(ctx, c, display, want.Name); err == nil {
			s.went(display, page)
		}
		return err
	})
	return page, opened, err
}

// Front brings the window with a page that is on the display already to the front, the page as it is, and says whether
// there was one. hidden pages do not count.
func (s *Service) Front(ctx context.Context, display int, hidden func(agenttools.WebPage) bool) (bool, error) {
	there := false
	err := s.do(ctx, func(c *deviceapi.Client) error {
		ps, err := c.WebPages(ctx, &display)
		if err != nil {
			return err
		}
		mine := slices.DeleteFunc(ps.Pages, func(p deviceapi.WebPage) bool { return p.Kind != "chromium" || hidden(toPage(p)) })
		if len(mine) == 0 {
			return nil
		}
		s.mu.Lock()
		last := s.last[display]
		s.mu.Unlock()
		at := slices.IndexFunc(mine, func(p deviceapi.WebPage) bool { return p.Visible != nil && *p.Visible })
		if at < 0 {
			at = max(0, slices.IndexFunc(mine, func(p deviceapi.WebPage) bool { return p.Page == last }))
		}
		there = true
		return window(ctx, c, display, "", false, session(mine[at]), s.OpenWait/2, s.poll)
	})
	return there, err
}

var errNoSessions = fmt.Errorf("%w: separate browser sessions are not supported by this phone yet", agenttools.ErrUnsupported)

func pageOf(ctx context.Context, c *deviceapi.Client, display int, name string) string {
	ps, err := c.WebPages(ctx, &display)
	if err != nil {
		return ""
	}
	found := ""
	for _, p := range ps.Pages {
		if p.Kind == "chromium" && session(p) == name && (found == "" || p.Visible != nil && *p.Visible) {
			found = p.Page
		}
	}
	return found
}

const (
	openWait = 20 * time.Second
	openPoll = 250 * time.Millisecond
	stopWait = 3 * time.Second
)

// Window opens url in Chromium. The windows of a run that just ended still count for a few seconds and may be all that
// Chromium takes.
func Window(ctx context.Context, c *deviceapi.Client, display int, url string, fresh bool, session string) error {
	return window(ctx, c, display, url, fresh, session, openWait/2, openPoll)
}

func window(ctx context.Context, c *deviceapi.Client, display int, url string, fresh bool, session string, wait, poll time.Duration) error {
	again := true
	for end := time.Now().Add(wait); ; {
		_, err := c.OpenBrowser(ctx, display, url, fresh, session)
		switch code := deviceapi.Code(err); {
		case code == "rejected" && again:
			again = false
		case code != "too_many_windows" || time.Now().After(end):
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

func (s *Service) open(ctx context.Context, c *deviceapi.Client, display int, name string) (string, bool, error) {
	if name != "" {
		if page := pageOf(ctx, c, display, name); page != "" {
			return page, false, nil
		}
	}
	if err := window(ctx, c, display, "about:blank", name != "", name, s.OpenWait/2, s.poll); err != nil {
		if errors.Is(deviceerr.Map(err), agenttools.ErrNotFound) {
			return "", false, fmt.Errorf("%w: display %d is not there, so Chromium could not be opened on it", agenttools.ErrNotFound, display)
		}
		return "", false, err
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, s.OpenWait)
	defer cancel()
	tick := time.NewTicker(s.poll)
	defer tick.Stop()
	for {
		if page := pageOf(ctx, c, display, name); page != "" {
			return page, true, nil
		}
		select {
		case <-ctx.Done():
			if err := parent.Err(); err != nil {
				return "", false, err
			}
			return "", false, fmt.Errorf("%w: Chromium was opened on display %d but showed no page within %s; it may be starting slowly or not responding: look at device_screenshot or device_ui_tree, then try web_navigate again", agenttools.ErrUnavailable, display, s.OpenWait)
		case <-tick.C:
		}
	}
}

func Content(s string, maxBytes int) (string, bool) {
	clean := textcap.Clean(s, maxBytes)
	if len(clean) <= maxBytes {
		return clean, len(s) > maxBytes
	}
	clean = clean[:maxBytes]
	for !utf8.ValidString(clean) {
		clean = clean[:len(clean)-1]
	}
	return clean, true
}

func line(s string, max int) string { return textcap.Line(s, max) }

func toLinks(in []deviceapi.WebLink) []agenttools.Link {
	out := make([]agenttools.Link, 0, min(len(in), MaxItems))
	for _, l := range in {
		if len(out) == MaxItems {
			break
		}
		href := line(l.URL, maxURL)
		if href == "" {
			continue
		}
		out = append(out, agenttools.Link{Href: href, Text: line(l.Text, maxLine)})
	}
	return out
}

func toImages(in []deviceapi.WebImage) []agenttools.ImageRef {
	out := make([]agenttools.ImageRef, 0, min(len(in), MaxItems))
	for _, m := range in {
		if len(out) == MaxItems {
			break
		}
		src := line(m.URL, maxURL)
		if src == "" {
			src = line(m.Inline, 200)
		}
		out = append(out, agenttools.ImageRef{Src: src, Alt: line(m.Alt, maxLine)})
	}
	return out
}

func toForms(in []deviceapi.WebForm) []agenttools.Form {
	out := make([]agenttools.Form, 0, min(len(in), MaxForms))
	for _, f := range in {
		if len(out) == MaxForms {
			break
		}
		form := agenttools.Form{Action: line(f.Action, maxURL), Method: line(f.Method, 16), Name: line(f.Name, 200), Fields: []agenttools.FormField{}}
		for _, x := range f.Fields {
			field := agenttools.FormField{
				Tag: line(x.Tag, 32), Type: line(x.Type, 32), Name: line(x.Name, 200), Label: line(x.Label, maxLine), Placeholder: line(x.Placeholder, 200),
				ValueOmitted: x.ValueOmitted || strings.EqualFold(x.Type, "password"), Checked: x.Checked, Required: x.Required, Disabled: x.Disabled, Visible: x.Visible,
			}
			if !field.ValueOmitted {
				field.Value = line(x.Value, maxLine)
			}
			for _, o := range x.Options {
				if len(field.Options) == maxOptions {
					break
				}
				field.Options = append(field.Options, line(o.Text, 200))
			}
			form.Fields = append(form.Fields, field)
		}
		out = append(out, form)
	}
	return out
}
