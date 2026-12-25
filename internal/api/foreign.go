package api

import (
	"html/template"
	"net/http"
	"strings"
)

const foreignPolicy = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

var foreignPage = template.Must(template.New("foreign").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Pages}}This address is only for shared pages{{else}}Popcan does not know this address{{end}}</title>
<style>
:root { color-scheme: light dark; font: 16px/1.5 system-ui, sans-serif }
main { max-width: 34rem; margin: 10vh auto; padding: 0 1.25rem }
h1 { font-size: 1.5rem; line-height: 1.25; margin: .25rem 0 1rem }
li { margin: .75rem 0 }
code, .name { overflow-wrap: anywhere }
</style>
</head>
<body><main>
<p class="name" dir="ltr">{{.Name}}</p>
{{if .Pages}}<h1>This address is only for shared pages</h1>
<p>It leads to the panel by mistake, so nothing is shown here.</p>
<p>If this is your server, send this address to the port for pages, 8081 unless you changed it. Your panel has an address of its own.</p>
<p>If somebody sent you a link, ask them to check it.</p>
{{else}}<h1>Popcan does not know this address</h1>
<p>For safety it opens only under addresses its owner has set. If this is your server:</p>
<ol>
<li>Open Popcan by the server's IP address, like this one:<br><code dir="ltr">http://192.0.2.10:8080</code></li>
<li>Sign in and go to Settings, Address.</li>
<li>Set <strong dir="ltr">{{.Name}}</strong> as your address. It replaces the address you have set now, if there is one, and that one stops working.</li>
</ol>
{{end}}</main></body>
</html>
`))

// foreign answers a request under a name that is not the panel's: a page for browsers, a line for everything else.
func foreign(w http.ResponseWriter, r *http.Request, name string, pages bool) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Add("Vary", "Accept")
	if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		line := "Popcan does not answer under this name. Open it by its IP address and set this name in Settings, Address."
		if pages {
			line = "This is the address of published pages, and it leads to the panel's port. Point it at the port for pages."
		}
		http.Error(w, line, http.StatusMisdirectedRequest)
		return
	}
	if len(name) > 253 {
		name = ""
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", foreignPolicy)
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusMisdirectedRequest)
	_ = foreignPage.Execute(w, struct {
		Name  string
		Pages bool
	}{name, pages})
}
