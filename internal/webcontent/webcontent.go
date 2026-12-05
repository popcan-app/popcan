package webcontent

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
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
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
}

type Service struct{ d Doer }

func New(d Doer) *Service { return &Service{d: d} }

func (s *Service) do(ctx context.Context, id string, f func(*deviceapi.Client) error) error {
	return mapErr(s.d.Do(ctx, id, func(c *deviceapi.Client) error {
		if !c.Hello().Has("web") {
			return agenttools.ErrUnsupported
		}
		return f(c)
	}))
}

func (s *Service) Pages(ctx context.Context, id string, display *int) ([]agenttools.WebPage, error) {
	out := []agenttools.WebPage{}
	err := s.do(ctx, id, func(c *deviceapi.Client) error {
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
		Visible: p.Visible != nil && *p.Visible,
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
		return "", agenttools.ErrNotFound
	}
	for _, p := range ps.Pages {
		if p.Visible != nil && *p.Visible {
			return p.Page, nil
		}
	}
	return ps.Pages[0].Page, nil
}

func (s *Service) Page(ctx context.Context, id string, display int, opts agenttools.PageOptions) (agenttools.Page, error) {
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
	err := s.do(ctx, id, func(c *deviceapi.Client) error {
		page, err := pick(ctx, c, display, opts.Page)
		if err != nil {
			return err
		}
		out.ID = page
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
	})
	if err != nil {
		return agenttools.Page{}, err
	}
	return out, nil
}

func (s *Service) Navigate(ctx context.Context, id string, display int, page, url string) (agenttools.Navigation, error) {
	if !agenttools.ValidNavigateURL(url) || (page != "" && !deviceapi.ValidPageID(page)) {
		return agenttools.Navigation{}, agenttools.ErrInvalid
	}
	var out agenttools.Navigation
	err := s.do(ctx, id, func(c *deviceapi.Client) error {
		target, err := pick(ctx, c, display, page)
		if err != nil {
			return err
		}
		n, err := c.WebNavigate(ctx, target, url, true)
		if err != nil {
			return err
		}
		out = agenttools.Navigation{ID: target, URL: line(n.URL, maxURL), Loaded: n.Loaded}
		return nil
	})
	if err != nil {
		return agenttools.Navigation{}, err
	}
	return out, nil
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

func mapErr(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	for _, own := range []error{agenttools.ErrNotFound, agenttools.ErrInvalid, agenttools.ErrUnsupported, agenttools.ErrTooLarge, agenttools.ErrUnavailable} {
		if errors.Is(err, own) {
			return own
		}
	}
	if errors.Is(err, devices.ErrNotFound) {
		return agenttools.ErrNotFound
	}
	if errors.Is(err, deviceapi.ErrInvalid) {
		return agenttools.ErrInvalid
	}
	switch deviceapi.Code(err) {
	case "not_found":
		return agenttools.ErrNotFound
	case "bad_params", "invalid_params":
		return agenttools.ErrInvalid
	case "too_large":
		return agenttools.ErrTooLarge
	case "unsupported", "unknown_method", "disabled":
		return agenttools.ErrUnsupported
	}
	return agenttools.ErrUnavailable
}
