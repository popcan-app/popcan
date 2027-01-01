package door

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/visitorpage"
)

// elsewhere leads a page visit to the one address at which an app can sign somebody in, and says whether it did. Who was let in
// here already, as the panel does it, stays until the app asks them to sign in.
func (d *Door) elsewhere(w http.ResponseWriter, r *http.Request, g gate, known bool) bool {
	if d.o.Places == nil || g.host == "" || g.page.Service != "" || !navigates(r) {
		return false
	}
	p, err := d.o.Places.SignInOf(r.Context(), g.page.App)
	if err != nil && !errors.Is(err, oidc.ErrOff) {
		d.o.Log.Warn("where people sign in to an app is not known", "app", g.page.App, "error", err)
	}
	if err != nil || !p.On || !p.Fixed || p.Address == "" || sameAddress(p.Address, g.address) {
		return false
	}
	if form, _, _ := strings.Cut(p.Form, "?"); known && (form == "" || r.URL.Path != form) {
		return false
	}
	to := strings.TrimSuffix(p.Address, "/") + r.URL.RequestURI()
	if f, ok := w.(framed); ok && f.inside {
		visitorpage.Apart(w, http.StatusUnauthorized, "Open "+g.page.Title+" in a tab of its own", "You sign in to it at another address, which this page cannot show.", "Open in a new tab", to)
		return true
	}
	send(w, to)
	return true
}

// sameAddress reads both as a browser does, so that nobody is sent in a circle for another way to write one address.
func sameAddress(a, b string) bool {
	x, y := written(a), written(b)
	return x != "" && x == y
}

func written(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	host, port := strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), u.Port()
	if a, err := netip.ParseAddr(host); err == nil {
		host = a.String()
	}
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port)
}
