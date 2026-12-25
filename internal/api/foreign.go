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
:root { color-scheme: light dark; --bg: #f6f5f2; --fg: #18181b; --soft: #62615c; --stage: #efeeea; font: 16px/1.5 Geist, system-ui, sans-serif }
@media (prefers-color-scheme: dark) { :root { --bg: #141416; --fg: #ecebe7; --soft: #a3a19b; --stage: #26262a } }
* { box-sizing: border-box; margin: 0 }
body { display: flex; min-height: 100vh; min-height: 100dvh; background: var(--bg); color: var(--fg); overflow-wrap: anywhere }
main { display: flex; flex-direction: column; min-width: 0; width: max(34rem, 44%); padding: 1.75rem 3.5rem 2.25rem }
main > * { width: 100%; max-width: 24rem; margin-inline: auto }
.logo { display: flex; align-items: center; gap: 7px; min-height: 2.5rem; font-size: 19px; line-height: 1; font-weight: 600; letter-spacing: -.025em }
.say { display: grid; gap: 1.75rem; margin-block: auto; padding-block: 2rem }
h1 { font-size: 1.875rem; line-height: 1.2; font-weight: 500; letter-spacing: -.025em; text-wrap: balance }
p, li { text-wrap: pretty }
h1 + p { margin-top: .625rem }
b { font-weight: 500 }
.soft, .name, code { color: var(--soft) }
.name, code { font-size: .875rem }
.more { display: grid; gap: .75rem }
ol { display: grid; gap: 1.25rem; padding: 0; list-style: none; counter-reset: step }
li { display: grid; grid-template-columns: .75rem minmax(0, 1fr); gap: .625rem 1rem; counter-increment: step }
li::before { content: counter(step); color: var(--soft) }
code { grid-column: 2; font-family: "Geist Mono", ui-monospace, monospace }
.stage { position: relative; flex: 1; min-width: 0; margin: .75rem .75rem .75rem 0; border-radius: 1.5rem; background: var(--stage); overflow: hidden }
.stage svg { position: absolute; inset: 0; width: 100%; height: 100%; opacity: .09 }
.stage path { transform-box: fill-box; transform-origin: center }
@media (max-width: 63.99rem) {
body { flex-direction: column }
main { order: 2; flex: 1; width: 100%; padding: .75rem 1.25rem 1.25rem }
.say { margin-top: 0; padding-block: 1.25rem 2rem; gap: 1.25rem }
.stage { flex: none; height: 10rem; margin: 0; border-radius: 0 }
}
@media (max-width: 63.99rem) and (max-height: 39.99rem) { .stage { display: none } }
</style>
</head>
<body>
<main>
<div class="logo" aria-hidden="true"><svg width="24" height="24" viewBox="0 0 100 100" fill="currentColor" fill-rule="evenodd"><path d="M50 4A46 46 0 1 1 50 96A46 46 0 1 1 50 4ZM50 11A39 39 0 1 0 50 89A39 39 0 1 0 50 11Z"/><path d="M35.39 30.88C35.39 35.39 36.29 38.09 39.45 38.54C41.7 38.82 43.51 37.64 44.86 37.01L55.14 37.01C56.49 37.64 58.3 38.82 60.55 38.54C63.71 38.09 64.61 35.39 64.61 30.88C64.61 24.88 58.61 18.56 50 18.56C41.39 18.56 35.39 24.88 35.39 30.88Z" transform="matrix(0.8 0 0 0.8 10 -0.288)"/><path d="M35.72 67.7A14.28 15.3 0 0 0 64.28 67.7L64.28 49.1A14.28 15.3 0 0 0 35.72 49.1ZM41.3 46.58L41.3 50A8.7 8.7 0 0 0 58.7 50L58.7 46.58A1.77 1.77 0 0 0 55.16 46.58L55.16 50A5.16 5.16 0 0 1 44.84 50L44.84 46.58A1.77 1.77 0 0 0 41.3 46.58ZM50 47.8A2.2 2.2 0 1 0 50 52.2A2.2 2.2 0 1 0 50 47.8ZM40.5 64.5Q40.5 62 43 62L57 62Q59.5 62 59.5 64.5L59.5 66A9.5 13 0 0 1 40.5 66Z"/></svg>popcan</div>
<div class="say">
{{if .Pages}}<header><h1>This address is only for shared pages</h1>
<p class="soft">It leads to the panel by mistake, so nothing is shown here.</p></header>
<div class="more"><p>If this is your server, send this address to the port for pages, 8081 unless you changed it. Your panel has an address of its own.</p>
<p class="soft">If somebody sent you a link, ask them to check it.</p></div>
{{else}}<header><h1>Popcan does not know this address</h1>
<p class="soft">For safety it opens only under addresses its owner has set. If this is your server:</p></header>
<ol role="list">
<li><span>Open Popcan by the server's IP address, like this one.</span><code dir="ltr">http://192.0.2.10:8080</code></li>
<li><span>Sign in with your password and go to Settings, Address.</span></li>
<li><span>Set {{if .Name}}<b><bdi>{{.Name}}</bdi></b>{{else}}this address{{end}} as your address. It replaces the address you have set now, if there is one, and that one stops working.</span></li>
</ol>
{{end}}</div>
{{if .Name}}<p class="name"><bdi>{{.Name}}</bdi></p>
{{end}}</main>
<div class="stage" aria-hidden="true"><svg viewBox="0 0 800 800" preserveAspectRatio="xMidYMid slice" fill="currentColor"><rect x="366" y="90" width="68" height="800" rx="34"/><path transform="rotate(-4)" d="M210 170H610L710 250L610 330H210A40 40 0 0 1 170 290V210A40 40 0 0 1 210 170Z"/><path transform="rotate(5)" d="M600 390H230L130 470L230 550H600A40 40 0 0 0 640 510V430A40 40 0 0 0 600 390Z"/></svg></div>
</body>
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
