package appmsg

import (
	"encoding/json"
	"errors"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/appin"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/msgscan"
)

var (
	errForm  = errors.New("appmsg: neither JSON nor a form")
	errEmpty = errors.New("appmsg: no message")
)

// important is the priority from which Gotify's own app makes a sound.
const important = 8

type said struct {
	title, text, link string
	important         bool
}

var forms = map[string]func(f fields) said{"/message": gotify, "/notify": apprise}

func read(form func(f fields) said, app, contentType string, body []byte) (appposts.Post, error) {
	f, err := fieldsOf(contentType, body)
	if err != nil {
		return appposts.Post{}, err
	}
	m := form(f)
	p := appposts.Post{App: app, Kind: appposts.Message, Title: appin.Title(m.title), Text: appin.Text(m.text), Important: m.important}
	p.Links = appin.Links([]msgscan.Anchor{{URL: m.link}}, p.Title+" "+p.Text)
	if p.Title+p.Text == "" {
		return appposts.Post{}, errEmpty
	}
	return p, nil
}

func gotify(f fields) said {
	var extras struct {
		Notification struct {
			Click struct {
				URL string `json:"url"`
			} `json:"click"`
		} `json:"client::notification"`
	}
	_ = json.Unmarshal(f["extras"], &extras)
	priority, _ := strconv.ParseFloat(strings.TrimSpace(f.text("priority")), 64)
	return said{title: f.text("title"), text: f.text("message"), link: extras.Notification.Click.URL, important: priority >= important}
}

func apprise(f fields) said {
	return said{
		title: f.text("title"), text: f.text("body"),
		important: f.text("type") == "failure" || slices.Contains(f.list("urls"), appposts.MarkImportant),
	}
}

// fields are those of a request in the form of JSON, also when it was sent as a form.
type fields map[string]json.RawMessage

func fieldsOf(contentType string, body []byte) (fields, error) {
	kind, _, _ := mime.ParseMediaType(contentType)
	switch kind {
	case "application/json", "":
		f := fields{}
		if json.Unmarshal(body, &f) != nil {
			return nil, errEmpty
		}
		return f, nil
	case "application/x-www-form-urlencoded":
		all, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, errEmpty
		}
		f := fields{}
		for name, v := range all {
			if f[name], err = json.Marshal(v[0]); err != nil {
				return nil, errEmpty
			}
		}
		return f, nil
	}
	return nil, errForm
}

// text is a word or a number, and nothing for all else.
func (f fields) text(name string) string {
	var s string
	if json.Unmarshal(f[name], &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(f[name], &n) == nil {
		return n.String()
	}
	return ""
}

func (f fields) list(name string) []string {
	var all []string
	if json.Unmarshal(f[name], &all) == nil {
		return all
	}
	return strings.FieldsFunc(f.text(name), func(r rune) bool { return r == ',' || r == ' ' })
}
