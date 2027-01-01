package door_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/store"
)

type places map[string]oidc.Place

func (p places) SignInOf(_ context.Context, app string) (oidc.Place, error) {
	at, ok := p[app]
	if !ok {
		return at, oidc.ErrOff
	}
	if at.Address == "broken" {
		return at, errors.New("no database")
	}
	return at, nil
}

// fixedAt is a home where notes can sign people in at this address alone.
func fixedAt(t *testing.T, p oidc.Place) *house {
	t.Helper()
	h := atHome(t)
	h.stored.Frames = func(context.Context, string) bool { return true }
	h.signsInAt(p)
	return h
}

const byName = "http://popcan.local:8101"

func signInAt(address string) oidc.Place {
	return oidc.Place{Address: address, Form: "/signin?direct=1", On: true, Fixed: true}
}

func TestAVisitAtAnotherAddressGoesToTheOneThatSignsIn(t *testing.T) {
	t.Parallel()
	h := fixedAt(t, signInAt(byName))
	b := h.browser()
	a := b.ask(http.MethodGet, notesAt+"/lists/a%2Fb?q=x%26y", accepts)
	if a.StatusCode != http.StatusSeeOther || a.Header.Get("Location") != byName+"/lists/a%2Fb?q=x%26y" || a.Header.Get("Cache-Control") != "no-store" || len(a.Cookies()) != 0 {
		t.Fatal(a.StatusCode, a.Header)
	}
	if a = b.ask(http.MethodGet, a.Header.Get("Location"), accepts); !strings.HasPrefix(a.Header.Get("Location"), "http://popcan.local:8080/open/notes?n=") {
		t.Error("the known address leads on", a.Header)
	}
	if a = b.ask(http.MethodGet, notesAt+"//evil.example/x", accepts); a.Header.Get("Location") != byName+"//evil.example/x" {
		t.Error(a.Header)
	}
	for what, heads := range map[string][]string{"a part": nil, "a script": {accepts, "Sec-Fetch-Mode: cors"}} {
		if a = b.ask(http.MethodGet, notesAt+"/x.js", heads...); a.StatusCode != http.StatusUnauthorized || a.Header.Get("Location") != "" {
			t.Error(what, a.StatusCode, a.Header)
		}
	}
	if a = b.ask(http.MethodPost, notesAt+"/", accepts); a.StatusCode != http.StatusUnauthorized {
		t.Error("a form", a.StatusCode)
	}
	if h.reached() != 0 {
		t.Error("the app began something")
	}
}

func TestWhoIsInStaysUntilTheAppAsksThemToSignIn(t *testing.T) {
	t.Parallel()
	p := signInAt(notesAt)
	h := fixedAt(t, p)
	b := h.browser()
	b.end("notes", notesAt, b.begin("notes", notesAt))
	p.Address = byName
	h.signsInAt(p)
	if a := b.ask(http.MethodGet, notesAt+"/", accepts); a.StatusCode != http.StatusOK || a.body != "the app" {
		t.Fatal(a.StatusCode, a.Header)
	}
	if a := b.ask(http.MethodGet, notesAt+"/signin?callbackUrl=%2Flists", accepts); a.Header.Get("Location") != byName+"/signin?callbackUrl=%2Flists" {
		t.Error("the app's own sign-in", a.StatusCode, a.Header)
	}
	a := b.ask(http.MethodGet, notesAt+"/signin", "Sec-Fetch-Mode: navigate", "Sec-Fetch-Dest: iframe")
	if a.StatusCode != http.StatusUnauthorized || !strings.Contains(a.body, `href="`+byName+`/signin" target="_blank"`) || a.Header.Get("Location") != "" {
		t.Error("in a frame", a.StatusCode, a.body)
	}
	if a := b.ask(http.MethodPost, notesAt+"/signin", accepts, "Origin: "+notesAt); a.StatusCode != http.StatusOK {
		t.Error("a form of the page", a.StatusCode)
	}
}

func (h *house) signsInAt(p oidc.Place) {
	h.door = door.New(door.Options{
		Q: h.store.Q, Names: h.stored, Keys: h.keys, Ports: h.stored, Apps: h.stored, Rights: h.stored, Dialer: h.dialer, Now: h.now, Log: store.NopLogger(), Places: places{"notes": p},
		Panel: func(context.Context) string { return "" }, PanelPort: func(context.Context) int { return 8080 }, On: func(context.Context) bool { return true },
	})
}

func TestNobodyIsSentElsewhereWithoutNeed(t *testing.T) {
	t.Parallel()
	change := func(f func(*oidc.Place)) oidc.Place {
		p := signInAt(byName)
		f(&p)
		return p
	}
	for what, c := range map[string]struct {
		place oidc.Place
		at    string
	}{
		"off":               {change(func(p *oidc.Place) { p.On = false }), notesAt},
		"many ways back":    {change(func(p *oidc.Place) { p.Fixed = false }), notesAt},
		"no known address":  {signInAt(""), notesAt},
		"not read":          {signInAt("broken"), notesAt},
		"already there":     {signInAt(notesAt), notesAt},
		"written otherwise": {signInAt("http://[FD00:0::1]:8101/"), "http://[fd00::1]:8101"},
		"another app":       {signInAt(byName), photosAt},
	} {
		h := fixedAt(t, c.place)
		a := h.browser().ask(http.MethodGet, c.at+"/", accepts)
		if a.StatusCode != http.StatusSeeOther || !strings.Contains(a.Header.Get("Location"), ":8080/open/") {
			t.Error(what, a.StatusCode, a.Header)
		}
	}
}
