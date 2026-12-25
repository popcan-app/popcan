package devicesapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxReaderForms  = 20
	maxReaderFields = 50
)

type ReaderField struct {
	Label    string `json:"label,omitempty"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
}

type ReaderForm struct {
	Name   string        `json:"name,omitempty"`
	Fields []ReaderField `json:"fields"`
}

// ReaderPage is the web page a display shows, as a document: what it says and the forms it asks to fill in.
type ReaderPage struct {
	Title     string       `json:"title"`
	URL       string       `json:"url"`
	Markdown  string       `json:"markdown"`
	Truncated bool         `json:"truncated,omitempty"`
	Forms     []ReaderForm `json:"forms"`
}

// ReaderOf shapes a page and its forms the way the Reader shows them; field values never travel.
func ReaderOf(p agenttools.Page, forms []agenttools.Form) ReaderPage {
	out := ReaderPage{Title: p.Title, URL: p.URL, Markdown: p.Markdown, Truncated: p.Truncated, Forms: []ReaderForm{}}
	for _, f := range forms {
		if len(out.Forms) == maxReaderForms {
			break
		}
		rf := ReaderForm{Name: textcap.Line(f.Name, 200), Fields: []ReaderField{}}
		for _, x := range f.Fields {
			if !x.Visible || x.Type == "hidden" || len(rf.Fields) == maxReaderFields {
				continue
			}
			label := textcap.Line(x.Label, 200)
			if label == "" {
				label = textcap.Line(x.Placeholder, 200)
			}
			if label == "" {
				label = textcap.Line(x.Name, 200)
			}
			rf.Fields = append(rf.Fields, ReaderField{Label: label, Type: textcap.Line(x.Type, 40), Required: x.Required})
		}
		if len(rf.Fields) > 0 {
			out.Forms = append(out.Forms, rf)
		}
	}
	return out
}

// ErrReaderExcluded is a page shown by an app of a11y.excludePackages: the Reader shows nothing of it.
var ErrReaderExcluded = errors.New("this app is excluded from accessibility")

func readerErr(err error) error {
	switch {
	case errors.Is(err, ErrReaderExcluded):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, agenttools.ErrNotFound):
		return huma.Error404NotFound("this screen shows no web page")
	case errors.Is(err, agenttools.ErrUnsupported):
		return huma.Error501NotImplemented("this phone cannot read web pages")
	case errors.Is(err, agenttools.ErrUnavailable):
		return huma.Error503ServiceUnavailable("the browser does not answer")
	}
	return Err(err)
}

func (h *Handler) registerReader(s *api.Server) {
	api.Register(s, op("devices-a11y-reader", http.MethodGet, "/api/v1/device/displays/{display}/reader", "The web page a display shows, as a document for the Reader of the text view", scopeA11y),
		func(ctx context.Context, in *DisplayPath) (*struct{ Body ReaderPage }, error) {
			if h.reader == nil {
				return nil, huma.Error501NotImplemented("the Reader is not wired")
			}
			if h.a11yOn != nil && !h.a11yOn(ctx) {
				return nil, huma.Error409Conflict("accessibility mode is off")
			}
			ctx, cancel := context.WithTimeout(ctx, callWait)
			defer cancel()
			p, err := h.reader(ctx, in.Display)
			if err != nil {
				return nil, readerErr(err)
			}
			if m := h.hidden(ctx); m.Active() {
				p.Title, p.URL, p.Markdown = m.Text(p.Title), m.Text(p.URL), m.Text(p.Markdown)
			}
			return &struct{ Body ReaderPage }{Body: p}, nil
		})
	api.Register(s, op("devices-input-fill-code", http.MethodPost, "/api/v1/device/text/fill-code", "Type the newest one-time code the owner got into the focused field (owner only)", scopeWrite),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Found bool   `json:"found" doc:"Whether there was a code to type"`
				From  string `json:"from,omitempty" doc:"Who sent it; the code itself never comes back"`
			}
		}, error,
		) {
			if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
				return nil, huma.Error403Forbidden("codes are typed for the owner's panel session")
			}
			if h.code == nil {
				return nil, huma.Error501NotImplemented("codes are not wired")
			}
			out := &struct {
				Body struct {
					Found bool   `json:"found" doc:"Whether there was a code to type"`
					From  string `json:"from,omitempty" doc:"Who sent it; the code itself never comes back"`
				}
			}{}
			code, from, ok := h.code(ctx)
			if !ok {
				return out, nil
			}
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.Commit(ctx, 0, code) })
			if err != nil {
				return nil, err
			}
			out.Body.Found, out.Body.From = true, textcap.Line(from, 200)
			return out, nil
		})
}
