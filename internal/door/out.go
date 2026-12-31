package door

import (
	"html/template"
	"net/http"

	"github.com/popcan-app/popcan/internal/visitorpage"
)

const outPath = ownPath + "/out"

type link struct {
	Text, Href string
	// Top leaves a frame.
	Top bool
}

var choice = template.Must(template.New("choice").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>{{.Style}}
main { display: grid; align-content: center; padding: 2.5rem 1.5rem 16vh }
main > div { display: grid; justify-items: center; gap: 1rem; width: 100%; max-width: 30rem; margin: 0 auto; text-align: center }
nav { display: flex; flex-wrap: wrap; justify-content: center; gap: .5rem; margin-top: 1rem }
</style>
</head>
<body><main><div>
<h1>{{.Title}}</h1>
{{with .Text}}<p class="soft">{{.}}</p>
{{end}}{{with .Links}}<nav>{{range $n, $l := .}}<a class="{{if $n}}quiet{{else}}solid{{end}}" href="{{$l.Href}}"{{if $l.Top}} target="_top"{{end}}>{{$l.Text}}</a>{{end}}</nav>
{{end}}</div></main></body>
</html>
`))

// choose is a page of the door with more than one way on.
func choose(w http.ResponseWriter, status int, title, text string, links ...link) {
	visitorpage.Head(w, "text/html")
	w.WriteHeader(status)
	_ = choice.Execute(w, struct {
		Style       template.CSS
		Title, Text string
		Links       []link
	}{visitorpage.Style, title, text, links})
}

// left is where an app sends the browser after a sign-out. It ends nothing here, and where the app wants to go on to is ignored:
// its page would sign the visitor in again at once.
func (d *Door) left(w http.ResponseWriter, r *http.Request, g gate) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	title, again := "You are signed out", "Open again"
	if v, err := d.visitor(r, g); err == nil && d.o.Rights.May(r.Context(), v, g.page.App) == nil {
		title, again = "You are signed out of "+g.page.Title, "Open "+g.page.Title+" again"
	}
	links := []link{{Text: again, Href: startOf("", g.page.Web.Path)}}
	if g.panel != "" {
		links = append(links, link{Text: "To the panel", Href: g.panel + "/", Top: true})
	}
	choose(w, http.StatusOK, title, "", links...)
}
