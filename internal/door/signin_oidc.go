package door

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/visitorpage"
)

const askPath = ownPath + "/signin"

// asked answers an app that wants to know who is there. The browser is at the app's own address and sees no page, unless
// something is wrong.
func (d *Door) asked(w http.ResponseWriter, r *http.Request, g gate) {
	ctx, app := r.Context(), g.page.App
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var err error
	if g.visitor, err = d.visitor(r, g); err == nil {
		err = d.o.Rights.May(ctx, g.visitor, app)
	}
	if err != nil {
		d.refuse(w, r, g, err)
		return
	}
	if !navigates(r) {
		http.Error(w, "only a page that is opened signs somebody in", http.StatusForbidden)
		return
	}
	d.seen(r, g)
	if g.page.State != Open {
		closed(w, g.page)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		d.unanswered(w, r, g, oidc.ErrAsk)
		return
	}
	to, err := d.o.OneSignIn.Answer(ctx, app, oidc.Who{Person: g.visitor.Person, Session: g.visitor.Session}, oidc.Asked{Query: query, At: g.address, From: oidc.Browser})
	if err != nil {
		d.unanswered(w, r, g, err)
		return
	}
	send(w, to)
}

func (d *Door) unanswered(w http.ResponseWriter, r *http.Request, g gate, err error) {
	title, owner := g.page.Title, g.visitor.Person == ""
	again := link{Text: "Try again", Href: startOf("", g.page.Web.Path)}
	withPassword := func(status int, head, text string) {
		links := []link{again}
		if no, ok := errors.AsType[*oidc.Refused](err); ok && owner && no.Form != "" {
			text += " The password is on the page of " + title + " in the panel."
			links = append(links, link{Text: "Use the password", Href: startOf(no.Form, g.page.Web.Path)})
		}
		choose(w, status, head, text, links...)
	}
	switch {
	case errors.Is(err, oidc.ErrClosed):
		d.refuse(w, r, g, ErrClosed)
	case errors.Is(err, oidc.ErrAsk):
		choose(w, http.StatusBadRequest, title+" asked for something else", "Nobody was signed in, because this is not how an app asks who you are.", again)
	case errors.Is(err, oidc.ErrBack):
		choose(w, http.StatusBadRequest, title+" wants you to go somewhere else", "Nobody was signed in, because the address to go back to is not one of this app.", again)
	case errors.Is(err, oidc.ErrCircle):
		withPassword(http.StatusForbidden, title+" did not take the sign-in", "It sent you back here again and again.")
	case errors.Is(err, oidc.ErrOff):
		w.Header().Set("Retry-After", "60")
		if owner {
			withPassword(http.StatusServiceUnavailable, title+" cannot sign you in now", "The sign-in with the panel does not work in this app at the moment.")
			return
		}
		choose(w, http.StatusServiceUnavailable, title+" cannot be opened now", "Please try again later. The owner sees in the panel what is wrong.", again)
	case errors.Is(err, oidc.ErrNotJoined):
		head, text := "Open "+title+" from the panel", "You have an account in it already, and only the panel can sign you in there."
		if g.panel == "" {
			choose(w, http.StatusForbidden, head, text)
			return
		}
		visitorpage.Apart(w, http.StatusForbidden, head, text, "Open "+title, g.opening(g.panel))
	default:
		d.refuse(w, r, g, err)
	}
}

// seen tells where the owner opens the main page of an app. Anybody can send any Host, so only a page opened with a session of theirs counts.
func (d *Door) seen(r *http.Request, g gate) {
	if d.o.Seen != nil && g.page.Service == "" && g.visitor.Session != "" && g.visitor.Person == "" && navigates(r) {
		d.o.Seen(r.Context(), g.page.App, g.address)
	}
}
