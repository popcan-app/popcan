package publicpage

import (
	"html/template"
	"strings"
)

var document = template.Must(template.New("page").Parse(`<!doctype html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
{{with .Description}}<meta name="description" content="{{.}}">
{{end}}<script type="module" src="{{.Script}}"></script>
</head>
<body>{{with .Note}}<p role="note">{{.}}</p>
{{end}}<div id="root"></div></body>
</html>
`))

// Script is the name of the file with the browser half, a new one for each version.
func (p Page) Script() string { return "page-" + p.Version + ".js" }

// Document is the HTML around a page. It only names the script: code written into HTML could end its element early.
// note is Popcan's own word above the page, for a preview.
func (p Page) Document(note string) (string, error) {
	var b strings.Builder
	err := document.Execute(&b, map[string]string{"Title": p.Title, "Description": p.Description, "Script": p.Script(), "Note": note})
	return b.String(), err
}
