package deviceapi

import (
	"context"
	"encoding/json"
	"unicode/utf8"
)

const (
	DefaultWebBytes = 1 << 20
	MaxWebBytes     = 4 << 20
	maxWebPages     = 256
	maxWebItems     = 2000
	maxWebForms     = 200
	maxWebFields    = 500
	maxWebOptions   = 200
	maxWebURL       = 8192
	maxWebText      = 4096
	maxWebShort     = 512
	maxPageID       = 256
	maxNavigateURL  = 8192
)

var webFormats = map[string]bool{"html-clean": true, "markdown": true, "text": true, "links": true, "images": true}

type WebPage struct {
	Page     string `json:"page"`
	Kind     string `json:"kind"`
	Browser  string `json:"browser"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Package  string `json:"package,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Display  *int   `json:"display,omitempty"`
	Displays []int  `json:"displays,omitempty"`
	WindowID int    `json:"windowId,omitempty"`
	Slot     string `json:"slot,omitempty"`
	Attached *bool  `json:"attached,omitempty"`
	Visible  *bool  `json:"visible,omitempty"`
}

type WebPages struct {
	Pages       []WebPage `json:"pages"`
	Unreachable []string  `json:"unreachable"`
	WebViews    string    `json:"webviews"`
}

type WebLink struct {
	URL     string `json:"url"`
	Text    string `json:"text"`
	Title   string `json:"title,omitempty"`
	Rel     string `json:"rel,omitempty"`
	Visible bool   `json:"visible"`
}

type WebImage struct {
	URL     string `json:"url,omitempty"`
	Inline  string `json:"inline,omitempty"`
	Alt     string `json:"alt"`
	Title   string `json:"title,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Visible bool   `json:"visible"`
}

type WebSnapshotRequest struct {
	Page      string `json:"page"`
	Format    string `json:"format"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	Main      *bool  `json:"main,omitempty"`
	Max       int    `json:"max,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type WebSnapshot struct {
	Page      string     `json:"page"`
	URL       string     `json:"url"`
	Title     string     `json:"title"`
	Format    string     `json:"format"`
	Content   string     `json:"content,omitempty"`
	Bytes     int        `json:"bytes"`
	Truncated bool       `json:"truncated"`
	Links     []WebLink  `json:"links,omitempty"`
	Images    []WebImage `json:"images,omitempty"`
}

type WebOption struct {
	Value    string `json:"value"`
	Text     string `json:"text"`
	Selected bool   `json:"selected,omitempty"`
}

type WebField struct {
	Tag          string      `json:"tag"`
	Type         string      `json:"type,omitempty"`
	Name         string      `json:"name,omitempty"`
	ID           string      `json:"id,omitempty"`
	Label        string      `json:"label,omitempty"`
	Placeholder  string      `json:"placeholder,omitempty"`
	Value        string      `json:"value,omitempty"`
	ValueOmitted bool        `json:"valueOmitted,omitempty"`
	Checked      bool        `json:"checked,omitempty"`
	Required     bool        `json:"required,omitempty"`
	Disabled     bool        `json:"disabled,omitempty"`
	ReadOnly     bool        `json:"readOnly,omitempty"`
	Multiple     bool        `json:"multiple,omitempty"`
	Autocomplete string      `json:"autocomplete,omitempty"`
	Options      []WebOption `json:"options,omitempty"`
	Visible      bool        `json:"visible"`
}

type WebForm struct {
	Action     string `json:"action,omitempty"`
	Method     string `json:"method,omitempty"`
	Name       string `json:"name,omitempty"`
	ID         string `json:"id,omitempty"`
	Standalone bool   `json:"standalone,omitempty"`
	// Frame is true for a form inside a frame of the page, whose origin may not be the page's.
	Frame  InFrame    `json:"frame,omitempty"`
	Fields []WebField `json:"fields"`
}

// InFrame is true for any frame the device names; its name is the page's own and is not kept.
type InFrame bool

func (f *InFrame) UnmarshalJSON(b []byte) error {
	s := string(b)
	*f = s != "null" && s != "false" && s != `""`
	return nil
}

type WebForms struct {
	Page      string    `json:"page"`
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	Forms     []WebForm `json:"forms"`
	Truncated bool      `json:"truncated"`
}

type WebNavigation struct {
	Page   string `json:"page"`
	URL    string `json:"url"`
	Loaded bool   `json:"loaded"`
}

func ValidPageID(id string) bool {
	if id == "" || len(id) > maxPageID {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' && c != '/' && c != ':' {
			return false
		}
	}
	return true
}

func (c *Client) WebPages(ctx context.Context, display *int) (WebPages, error) {
	p := map[string]int{}
	if display != nil {
		p["display"] = *display
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "web.pages", p, &raw); err != nil {
		return WebPages{Pages: []WebPage{}, Unreachable: []string{}}, err
	}
	return DecodeWebPages(raw)
}

func (c *Client) WebSnapshot(ctx context.Context, req WebSnapshotRequest) (WebSnapshot, error) {
	if !ValidPageID(req.Page) || !webFormats[req.Format] {
		return WebSnapshot{}, ErrInvalid
	}
	return c.webContent(ctx, "web.snapshot", req)
}

func (c *Client) WebLinks(ctx context.Context, page string, max int) (WebSnapshot, error) {
	return c.webList(ctx, "web.links", "links", page, max)
}

func (c *Client) WebImages(ctx context.Context, page string, max int) (WebSnapshot, error) {
	return c.webList(ctx, "web.images", "images", page, max)
}

func (c *Client) webList(ctx context.Context, method, format, page string, max int) (WebSnapshot, error) {
	if !ValidPageID(page) {
		return WebSnapshot{}, ErrInvalid
	}
	return c.webContent(ctx, method, WebSnapshotRequest{Page: page, Format: format, Max: max})
}

func (c *Client) webContent(ctx context.Context, method string, req WebSnapshotRequest) (WebSnapshot, error) {
	req.MaxBytes = clampBytes(req.MaxBytes)
	req.Max = min(max(req.Max, 0), maxWebItems)
	params := req
	if method != "web.snapshot" {
		params.Format = ""
	}
	var raw json.RawMessage
	if err := c.Call(ctx, method, webParams(params), &raw); err != nil {
		return WebSnapshot{}, err
	}
	return DecodeWebSnapshot(raw, req.MaxBytes)
}

func webParams(r WebSnapshotRequest) map[string]any {
	p := map[string]any{"page": r.Page, "maxBytes": r.MaxBytes}
	if r.Format != "" {
		p["format"] = r.Format
	}
	if r.Main != nil {
		p["main"] = *r.Main
	}
	if r.Max > 0 {
		p["max"] = r.Max
	}
	if r.TimeoutMs > 0 {
		p["timeoutMs"] = min(r.TimeoutMs, 30000)
	}
	return p
}

func clampBytes(n int) int {
	if n <= 0 {
		return DefaultWebBytes
	}
	return min(n, MaxWebBytes)
}

func (c *Client) WebForms(ctx context.Context, page string, max int) (WebForms, error) {
	if !ValidPageID(page) {
		return WebForms{}, ErrInvalid
	}
	p := map[string]any{"page": page}
	if max > 0 {
		p["max"] = min(max, 500)
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "web.forms", p, &raw); err != nil {
		return WebForms{}, err
	}
	return DecodeWebForms(raw)
}

func (c *Client) WebNavigate(ctx context.Context, page, url string, wait bool) (WebNavigation, error) {
	if !ValidPageID(page) || url == "" || len(url) > maxNavigateURL || !utf8.ValidString(url) || hasControl(url) {
		return WebNavigation{}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "web.navigate", map[string]any{"page": page, "url": url, "wait": wait}, &raw); err != nil {
		return WebNavigation{}, err
	}
	var out WebNavigation
	if len(raw) > 64<<10 || json.Unmarshal(raw, &out) != nil {
		return WebNavigation{}, ErrProtocol
	}
	out.Page, out.URL = truncate(out.Page, maxPageID), truncate(out.URL, maxWebURL)
	return out, nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func DecodeWebPages(raw []byte) (WebPages, error) {
	var out WebPages
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return WebPages{Pages: []WebPage{}, Unreachable: []string{}}, ErrProtocol
	}
	out.Pages = capSlice(out.Pages, maxWebPages)
	keep := out.Pages[:0]
	for _, p := range out.Pages {
		if !ValidPageID(p.Page) {
			continue
		}
		p.Kind = truncate(p.Kind, 16)
		p.Browser = truncate(p.Browser, maxWebShort)
		p.Title = truncate(p.Title, maxWebText)
		p.URL = truncate(p.URL, maxWebURL)
		p.Package = truncate(p.Package, maxWebShort)
		p.Displays = capSlice(p.Displays, 64)
		keep = append(keep, p)
	}
	out.Pages = keep
	out.Unreachable = capSlice(out.Unreachable, 64)
	for i, u := range out.Unreachable {
		out.Unreachable[i] = truncate(u, maxWebShort)
	}
	out.WebViews = truncate(out.WebViews, 16)
	return out, nil
}

func DecodeWebSnapshot(raw []byte, maxBytes int) (WebSnapshot, error) {
	var out WebSnapshot
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return WebSnapshot{}, ErrProtocol
	}
	maxBytes = clampBytes(maxBytes)
	out.Page = truncate(out.Page, maxPageID)
	out.URL = truncate(out.URL, maxWebURL)
	out.Title = truncate(out.Title, maxWebText)
	out.Format = truncate(out.Format, 16)
	if len(out.Content) > maxBytes {
		out.Content = truncate(out.Content, maxBytes)
		out.Truncated = true
	}
	if len(out.Links) > maxWebItems || len(out.Images) > maxWebItems {
		out.Truncated = true
	}
	out.Links = capSlice(out.Links, maxWebItems)
	for i := range out.Links {
		l := &out.Links[i]
		l.URL, l.Text, l.Title, l.Rel = truncate(l.URL, maxWebURL), truncate(l.Text, maxWebText), truncate(l.Title, maxWebText), truncate(l.Rel, maxWebShort)
	}
	out.Images = capSlice(out.Images, maxWebItems)
	for i := range out.Images {
		m := &out.Images[i]
		m.URL, m.Inline, m.Alt, m.Title = truncate(m.URL, maxWebURL), truncate(m.Inline, maxWebShort), truncate(m.Alt, maxWebText), truncate(m.Title, maxWebText)
	}
	out.Bytes = max(out.Bytes, 0)
	return out, nil
}

func DecodeWebForms(raw []byte) (WebForms, error) {
	var out WebForms
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return WebForms{Forms: []WebForm{}}, ErrProtocol
	}
	out.Page, out.URL, out.Title = truncate(out.Page, maxPageID), truncate(out.URL, maxWebURL), truncate(out.Title, maxWebText)
	if len(out.Forms) > maxWebForms {
		out.Truncated = true
	}
	out.Forms = capSlice(out.Forms, maxWebForms)
	for i := range out.Forms {
		f := &out.Forms[i]
		f.Action, f.Method, f.Name, f.ID = truncate(f.Action, maxWebURL), truncate(f.Method, 16), truncate(f.Name, maxWebShort), truncate(f.ID, maxWebShort)
		if len(f.Fields) > maxWebFields {
			out.Truncated = true
		}
		f.Fields = capSlice(f.Fields, maxWebFields)
		for j := range f.Fields {
			x := &f.Fields[j]
			x.Tag, x.Type, x.Name, x.ID = truncate(x.Tag, 32), truncate(x.Type, 32), truncate(x.Name, maxWebShort), truncate(x.ID, maxWebShort)
			x.Label, x.Placeholder, x.Value, x.Autocomplete = truncate(x.Label, maxWebText), truncate(x.Placeholder, maxWebText), truncate(x.Value, maxWebText), truncate(x.Autocomplete, maxWebShort)
			if x.ValueOmitted {
				x.Value = ""
			}
			if len(x.Options) > maxWebOptions {
				out.Truncated = true
			}
			x.Options = capSlice(x.Options, maxWebOptions)
			for k := range x.Options {
				o := &x.Options[k]
				o.Value, o.Text = truncate(o.Value, maxWebShort), truncate(o.Text, maxWebShort)
			}
		}
	}
	return out, nil
}
