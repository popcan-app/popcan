// Package visitorpage draws the server's own pages for visitors: one look, no script, and no word about what runs them.
package visitorpage

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Policy lets a page show itself, load nothing and post a form to its own site.
const Policy = "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// Style is the look all of these pages share.
const Style template.CSS = `
:root { color-scheme: light dark; --bg: #fbfbfa; --fg: #1d1d1b; --soft: #63635e; --line: #dededa; --pale: #b4b4ae; font: 17px/1.6 system-ui, sans-serif }
@media (prefers-color-scheme: dark) { :root { --bg: #171716; --fg: #ecece8; --soft: #a3a39c; --line: #353532; --pale: #5c5c57 } }
* { box-sizing: border-box }
body { margin: 0; background: var(--bg); color: var(--fg) }
main { min-height: 100vh; min-height: 100dvh }
h1 { margin: 0; font-size: 2.25rem; line-height: 1.12; font-weight: 500; letter-spacing: -.02em; text-wrap: balance; overflow-wrap: anywhere }
p { margin: 0; text-wrap: pretty; overflow-wrap: anywhere }
.soft { color: var(--soft) }
.solid, .quiet { display: inline-flex; align-items: center; justify-content: center; min-height: 3rem; padding: 0 1.5rem; border: 0; border-radius: 9rem; font: inherit; font-weight: 500; cursor: pointer }
.solid { background: var(--fg); color: var(--bg); text-decoration: none }
.quiet { background: none; color: var(--fg); padding: 0 1.25rem; text-decoration: underline; text-decoration-color: var(--pale); text-underline-offset: 6px }
:focus-visible { outline: 2px solid var(--fg); outline-offset: 3px }
@media (forced-colors: active) { .solid { border: 1px solid } }
`

type notice struct {
	Style             template.CSS
	Title, Text, Line string
	Again             bool
	Button, Href      string
	Apart             bool
}

var page = template.Must(template.New("notice").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>{{.Style}}
main { display: grid; align-content: center; gap: 2.5rem; padding: 2.5rem 0 16vh; overflow: hidden }
svg { display: block; margin: 0 auto; overflow: visible; color: var(--pale) }
div { display: grid; justify-items: center; gap: 1rem; width: 100%; max-width: 30rem; margin: 0 auto; padding: 0 1.5rem; text-align: center }
.solid { margin-top: 1rem }
</style>
</head>
<body><main>
<svg aria-hidden="true" width="240" height="96" viewBox="0 0 240 96" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="{{.Line}}"/></svg>
<div>
<h1>{{.Title}}</h1>
<p class="soft">{{.Text}}</p>
{{if .Again}}<a class="solid" href="">Try again</a>
{{else if .Button}}<a class="solid" href="{{.Href}}"{{if .Apart}} target="_blank" rel="noopener"{{end}}>{{.Button}}</a>
{{end}}</div>
</main></body>
</html>
`))

func draw(n notice) string {
	n.Style = Style
	var b strings.Builder
	if err := page.Execute(&b, n); err != nil {
		return n.Title
	}
	return b.String()
}

var (
	nothing = draw(notice{
		Title: "There is nothing here", Text: "The link may be incomplete, or it has ended. Check it, or ask the person whose page it was.",
		Line: "M-2000 48H72c20 0 26 10 28 30M2240 48H168c-20 0-26-10-28-30",
	})
	busy = draw(notice{
		Title: "A moment, please", Text: "Too many requests came in a short time. Wait a minute, then try again.", Again: true,
		Line: "M-2000 48H48c6 0 6-10 12-10s6 22 12 22 6-34 12-34 6 46 12 46 6-52 12-52 6 56 12 56 6-52 12-52 6 44 12 44 6-34 12-34 6 24 12 24 6-14 12-14 6 4 12 4H2240",
	})
	resting = draw(notice{
		Title: "Not available right now", Text: "This page cannot be shown at the moment. Please try again later.", Again: true,
		Line: pause,
	})
)

// Head sets what every one of these pages is sent with.
func Head(w http.ResponseWriter, kind string) {
	h := w.Header()
	h.Set("Content-Type", kind+"; charset=utf-8")
	h.Set("Content-Security-Policy", Policy)
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
}

func send(w http.ResponseWriter, status int, text string) {
	Head(w, "text/html")
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

// Nothing is the one answer for a link that never was, one that ended and one that was taken back.
func Nothing(w http.ResponseWriter) { send(w, http.StatusNotFound, nothing) }

// Busy says that too many requests came, and when to come again.
func Busy(w http.ResponseWriter, after time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(after.Seconds())+1))
	send(w, http.StatusTooManyRequests, busy)
}

// Resting says that nothing can be shown now, whether or not the link leads anywhere.
func Resting(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	send(w, http.StatusServiceUnavailable, resting)
}

const pause = "M-2000 48H50c36 0 34 30 70 30s34-30 70-30H2240"

// Say draws a notice of the caller's own words, such as why an app cannot be opened. An
// empty href leads to the same page again, no button to nowhere.
func Say(w http.ResponseWriter, status int, title, text, button, href string) {
	send(w, status, draw(notice{Title: title, Text: text, Line: pause, Button: button, Href: href}))
}

// Apart is Say with a button that opens a tab of its own, for a page that may stand in a frame.
func Apart(w http.ResponseWriter, status int, title, text, button, href string) {
	send(w, status, draw(notice{Title: title, Text: text, Line: pause, Button: button, Href: href, Apart: true}))
}
