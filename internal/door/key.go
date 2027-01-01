package door

import (
	"errors"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/devicekeys"
)

// byKey lets a device in by the key in its head. No browser sends that head by itself, so no page of a stranger can use it, and
// the door asks for no origin. A key that fits works also while others of the same address are stopped: nobody guesses 256 bits,
// and a household has one address.
func (d *Door) byKey(w http.ResponseWriter, r *http.Request, g *gate) (keyed, answered bool) {
	sent := r.Header.Values(devicekeys.Header)
	if len(sent) == 0 {
		return false, false
	}
	who, err := devicekeys.Holder{}, devicekeys.ErrWrong
	if len(sent) == 1 && d.o.Keys != nil {
		who, err = d.o.Keys.OpenApp(r.Context(), g.page.App, sent[0])
	}
	switch {
	case err == nil:
		g.visitor, g.anyone = Visitor{Key: who.ID, Person: who.Person}, false
		// An app of a phone keeps its cookies to itself and knows them by their own names, so they get no tags.
		g.host, g.apart, g.inside = "", false, false
		return true, false
	case !errors.Is(err, devicekeys.ErrWrong):
		d.refuse(w, r, *g, err)
		return false, true
	case g.anyone:
		return false, false
	}
	w.Header().Set("Cache-Control", "no-store")
	if _, wait := d.tries.of(g.page.App, false).keys.Add(api.VisitorOf(r), auth.HashToken(sent[0]), d.o.Now()); wait > 0 {
		tooMany(w, r, wait)
		return false, true
	}
	http.Error(w, "this key does not open this app", http.StatusUnauthorized)
	return false, true
}
