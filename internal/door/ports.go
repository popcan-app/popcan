package door

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/api"
)

// Home is how apps open at ports of their own, at the address of the panel in the home network.
type Home struct {
	// On is false where apps open at names, or nowhere.
	On bool
	// Host is the name or the address of the machine for whoever asks, or nothing while an app cannot be opened there.
	Host string
	// Public: the machine has a public address over http, so the ports let nobody in, whatever a request calls it.
	Public bool
	// Closed: the machine keeps the ports shut. Taken is the one that something else there uses.
	Closed bool
	Taken  int
}

// Ports finds the app that has a port of its own. An app that opens at a name has its address there in named. ErrNoAddress:
// it opens nowhere.
type Ports interface {
	AtPort(ctx context.Context, port int) (app, named string, err error)
}

var shared = netip.MustParsePrefix("100.64.0.0/10")

// HomeAddress says whether an address is one of a private network.
func HomeAddress(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || shared.Contains(a)
}

// HomeName says whether a host name without a port is an address of a private network, or a name that only such a network
// can have. Any other one may lead here from a stranger's page.
func HomeName(name string) bool {
	if a, err := netip.ParseAddr(name); err == nil {
		return a.Zone() == "" && HomeAddress(a)
	}
	return api.LocalName(name) && !strings.ContainsFunc(name, func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '.' && c != '_'
	})
}

func portAddress(host string, port int) string {
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

// atHome goes by the other end of the connection alone. A port at home has no proxy in front, and what a head says about
// the visitor could be said by anybody.
func atHome(r *http.Request) bool {
	for name := range r.Header {
		name = strings.ToLower(strings.ReplaceAll(name, "_", "-"))
		if strings.HasPrefix(name, "x-forwarded") || name == "forwarded" || name == "via" || name == "x-real-ip" {
			return false
		}
	}
	a := api.AddressOf(r)
	return a.IsValid() && HomeAddress(a)
}

func shut(w http.ResponseWriter) {
	say(w, http.StatusForbidden, "This app stays closed here", "At an address like this it opens only in the home network, because others could read passwords on the way. The owner can set up a secure address in the panel.", "")
}

// AtPort is the door at a port of the machine that one app has for itself.
func (d *Door) AtPort(port int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if !d.o.On(ctx) || d.o.Ports == nil {
			nobody(w)
			return
		}
		host := api.HostName(r.Host)
		_, notAddress := netip.ParseAddr(host)
		if _, at, err := net.SplitHostPort(r.Host); err != nil || at != strconv.Itoa(port) || notAddress != nil && !HomeName(host) {
			nobody(w)
			return
		}
		if !HomeName(host) || !atHome(r) {
			shut(w)
			return
		}
		app, named, err := d.o.Ports.AtPort(ctx, port)
		g := gate{page: Page{App: app, Title: app}, address: portAddress(host, port), host: host, path: r.URL, client: api.AddressOf(r), home: true}
		switch {
		case errors.Is(err, ErrNoAddress):
			shut(w)
		case err != nil:
			d.refuse(w, r, g, err)
		case named != "":
			visitorSay(w, http.StatusMisdirectedRequest, "This app has another address now", "Open it there, and change your bookmark.", "Open", named+"/")
		default:
			d.letIn(w, r, g)
		}
	})
}
