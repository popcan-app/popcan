package webcontent

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

	// slots has the page of each slot, for a Chromium that does not name the slot of a page. Whoever holds turn has it.
	turn  chan struct{}
	slots map[slotKey]string
}

type slotKey struct {
	display int
	slot    string
}

func New(d Doer) *Service {
	return &Service{d: d, OpenWait: 20 * time.Second, poll: 250 * time.Millisecond, turn: make(chan struct{}, 1), slots: map[slotKey]string{}}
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
		Slot: line(p.Slot, 32), Visible: p.Visible != nil && *p.Visible,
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

func pick(ctx context.Context, c *deviceapi.Client, display int, page string) (string, error) {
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
	for _, p := range ps.Pages {
		if p.Visible != nil && *p.Visible {
			return p.Page, nil
		}
	}
	return ps.Pages[0].Page, nil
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
		page, err := pick(ctx, c, display, opts.Page)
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
	err := s.do(ctx, func(c *deviceapi.Client) error {
		target, err := pick(ctx, c, display, page)
		if err != nil {
			return err
		}
		n, err := c.WebNavigate(ctx, target, url, true)
		if err != nil {
			return pageGone(target, err)
		}
		out = agenttools.Navigation{ID: target, URL: line(n.URL, maxURL), Loaded: n.Loaded}
		return nil
	})
	if err != nil {
		return agenttools.Navigation{}, err
	}
	return out, nil
}

func (s *Service) OpenBrowser(ctx context.Context, display int, slot ...string) (string, error) {
	var wantSlot string
	if len(slot) > 0 {
		wantSlot = slot[0]
		if wantSlot != "" && !deviceapi.ValidBrowserSlot(wantSlot) {
			return "", agenttools.ErrInvalid
		}
	}
	var page string
	if wantSlot != "" {
		select {
		case s.turn <- struct{}{}:
			defer func() { <-s.turn }()
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	err := s.do(ctx, func(c *deviceapi.Client) error {
		var err error
		page, err = s.open(ctx, c, display, wantSlot)
		return err
	})
	return page, err
}

// ofSlot is the page the slot has already, and all pages of Chromium there, nil when the phone does not say.
func (s *Service) ofSlot(ctx context.Context, c *deviceapi.Client, k slotKey) (string, map[string]bool) {
	open, page := map[string]bool{}, ""
	ps, err := c.WebPages(ctx, &k.display)
	if err != nil {
		return "", nil
	}
	for _, p := range ps.Pages {
		if p.Kind != "chromium" {
			continue
		}
		open[p.Page] = true
		if p.Slot == k.slot || p.Slot == "" && p.Page == s.slots[k] {
			page = p.Page
		}
	}
	for other, id := range s.slots {
		if other.display == k.display && !open[id] {
			delete(s.slots, other)
		}
	}
	return page, open
}

func (s *Service) open(ctx context.Context, c *deviceapi.Client, display int, wantSlot string) (string, error) {
	key, before := slotKey{display, wantSlot}, map[string]bool{}
	if wantSlot != "" {
		var page string
		if page, before = s.ofSlot(ctx, c, key); page != "" {
			return page, nil
		}
	}
	window, err := c.OpenBrowser(ctx, display, "about:blank", wantSlot != "", wantSlot)
	if err != nil {
		if errors.Is(deviceerr.Map(err), agenttools.ErrNotFound) {
			return "", fmt.Errorf("%w: display %d is not there, so Chromium could not be opened on it", agenttools.ErrNotFound, display)
		}
		return "", err
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, s.OpenWait)
	defer cancel()
	tick := time.NewTicker(s.poll)
	defer tick.Stop()
	for {
		ps, err := c.WebPages(ctx, &display)
		if err == nil {
			for _, p := range ps.Pages {
				if p.Kind != "chromium" {
					continue
				}
				if wantSlot == "" || p.Slot == wantSlot {
					return p.Page, nil
				}
				if p.Slot == "" && (!before[p.Page] || !window.Created) {
					// A page that may be somebody else's serves this call and is not kept for the slot.
					if window.Created && before != nil {
						s.slots[key] = p.Page
					}
					return p.Page, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			if err := parent.Err(); err != nil {
				return "", err
			}
			return "", fmt.Errorf("%w: Chromium was opened on display %d but showed no page within %s; it may be starting slowly or not responding: look at device_screenshot or device_ui_tree, then try web_navigate again", agenttools.ErrUnavailable, display, s.OpenWait)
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
