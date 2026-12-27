package spec

import (
	"net/http"
	"net/url"
	"strings"
)

// Unknown is the visitor when Popcan itself asks an app for its page.
const Unknown = "192.0.2.1"

// Forwarded are the heads of a proxy an app gets with every request to its page at that address. client may be empty.
func (w *Web) Forwarded(address, client string) map[string]string {
	u, err := url.Parse(address)
	if w.Unforwarded || err != nil {
		return map[string]string{}
	}
	port := u.Port()
	if port == "" {
		port = map[bool]string{true: "443", false: "80"}[u.Scheme == "https"]
	}
	out := map[string]string{"X-Forwarded-Proto": u.Scheme, "X-Forwarded-Host": u.Host, "X-Forwarded-Port": port}
	if client != "" {
		out["X-Forwarded-For"] = client
	}
	return out
}

// Browser are the heads of a browser that has the page at that address open and asks it for something.
func Browser(address, method string) map[string]string {
	out := map[string]string{
		"User-Agent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36",
		"Accept":     "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", "Accept-Language": "en-US,en;q=0.9", "Referer": address + "/",
	}
	if method != http.MethodGet && method != http.MethodHead {
		out["Origin"] = address
	}
	// Browsers name these only where they trust the page.
	if strings.HasPrefix(address, "https://") {
		out["Sec-Fetch-Site"], out["Sec-Fetch-Mode"], out["Sec-Fetch-Dest"] = "same-origin", "navigate", "document"
	}
	return out
}
