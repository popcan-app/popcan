package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/signin"
)

const (
	shopApp  = "com.example.shop"
	evilApp  = "com.example.evil"
	typedOne = "Marked-Passw0rd-71"
)

var (
	shopCert = strings.Repeat("ab", 32)
	evilCert = strings.Repeat("cd", 32)
)

type fillCase struct {
	st    *deviceapitest.State
	t     *signin.Typing
	pages *[]deviceapi.WebPage
	forms *deviceapi.WebForms
}

func window(id int, pkg string, layer int, nodes ...deviceapi.Node) deviceapi.Window {
	return deviceapi.Window{WindowID: id, Type: "application", Layer: layer, Package: pkg, Bounds: []int{0, 0, 360, 800}, Nodes: nodes}
}

func inFrontWindow(id int, pkg string, nodes ...deviceapi.Node) deviceapi.Window {
	w := window(id, pkg, 1, nodes...)
	w.Focused, w.Active = true, true
	return w
}

func input(ref, id string, password, focused bool) deviceapi.Node {
	return deviceapi.Node{Ref: ref, ID: id, Class: "android.widget.EditText", Editable: true, Password: password, Focused: focused, Bounds: []int{20, 134, 340, 174}}
}

// shopPhone has a small screen: with the race detector a picture of a real one takes seconds.
func shopPhone(st *deviceapitest.State) {
	st.Displays[0].Width, st.Displays[0].Height = 360, 800
	st.Packages = []deviceapi.Package{{Package: shopApp, Signers: []string{shopCert}}, {Package: evilApp, Signers: []string{evilCert}}, {Package: agenttools.Browser, Signers: []string{evilCert}}}
	st.Apps = append(st.Apps, deviceapi.App{Package: shopApp, Label: "Shop"})
	st.Tasks = []deviceapi.Task{{Package: shopApp}}
	st.Windows = []deviceapi.Window{inFrontWindow(1, shopApp, input("w1:0.0", shopApp+":id/login", false, false), input("w1:0.1", shopApp+":id/password", true, true))}
}

func TestFillOnlyWhereItBelongs(t *testing.T) {
	t.Parallel()
	page := func(c fillCase, url string, fields ...deviceapi.WebField) {
		c.t.Place = signin.Place{Site: "shop.example"}
		c.st.Tasks = []deviceapi.Task{{Package: agenttools.Browser}}
		c.st.Windows = []deviceapi.Window{inFrontWindow(7, agenttools.Browser, input("w7:0.0", agenttools.Browser+":id/url_bar", false, false), input("w7:0.1", "pass", true, true))}
		*c.pages = []deviceapi.WebPage{{Page: "p1", Kind: "chromium", WindowID: 7, URL: url}}
		*c.forms = deviceapi.WebForms{Page: "p1", URL: url, Forms: []deviceapi.WebForm{{Fields: fields}}}
	}
	pass := deviceapi.WebField{Tag: "input", Type: "password", ID: "pass", Visible: true}
	for name, tc := range map[string]struct {
		set  func(c fillCase)
		want string
		why  string
	}{
		"the app in front": {want: "w1:0.1"},
		"a named field": {set: func(c fillCase) {
			c.st.Windows[0].Nodes[1].Focused = false
			c.t.Element = &signin.Element{Resource: "password"}
		}, want: "w1:0.1"},
		"another app in front":          {set: func(c fillCase) { c.st.Tasks[0].Package = evilApp }, why: "not in front"},
		"another profile":               {set: func(c fillCase) { c.st.Tasks[0].User = 10 }, why: "not in front"},
		"another signer":                {set: func(c fillCase) { c.st.Packages[0].Signers = []string{evilCert} }, why: "not signed by"},
		"one more signer":               {set: func(c fillCase) { c.st.Packages[0].Signers = []string{shopCert, evilCert} }, why: "not signed by"},
		"no signer known":               {set: func(c fillCase) { c.st.Packages[0].Signers = nil; c.t.Place.Signers = nil }, why: "not signed by"},
		"a look-alike window":           {set: func(c fillCase) { c.st.Windows[0].Package = evilApp }, why: "no text field"},
		"a field of another app inside": {set: func(c fillCase) { c.st.Windows[0].Nodes[1].Package = evilApp }, why: "no text field"},
		"a window without focus":        {set: func(c fillCase) { c.st.Windows[0].Focused, c.st.Windows[0].Active = false, false }, why: "no text field"},
		"an overlay": {set: func(c fillCase) {
			w := window(9, evilApp, 5)
			w.Bounds = []int{0, 100, 360, 200}
			c.st.Windows = append(c.st.Windows, w)
		}, why: evilApp + " covers"},
		"an overlay with no name": {set: func(c fillCase) {
			w := window(9, "", 5)
			w.Bounds = nil
			c.st.Windows = append(c.st.Windows, w)
		}, why: "another window covers"},
		"a small window elsewhere": {set: func(c fillCase) {
			w := window(9, evilApp, 5)
			w.Bounds = []int{0, 660, 100, 760}
			c.st.Windows = append(c.st.Windows, w)
		}, want: "w1:0.1"},
		"the keyboard": {set: func(c fillCase) {
			w := window(9, deviceShell, 5)
			w.Type = "input_method"
			c.st.Windows = append(c.st.Windows, w)
		}, want: "w1:0.1"},
		"a password field that shows its text": {set: func(c fillCase) { c.st.Windows[0].Nodes[1].Password = false }, why: "shows what is typed"},
		"the focus is elsewhere":               {set: func(c fillCase) { c.st.Windows[0].Nodes[1].Focused = false }, why: "no text field"},
		"a hidden field":                       {set: func(c fillCase) { c.st.Windows[0].Nodes[1].Visible = new(false) }, why: "no text field"},
		"two fields fit": {set: func(c fillCase) {
			c.t.Element = &signin.Element{Class: "android.widget.EditText"}
		}, why: "more than one"},
		"the page": {set: func(c fillCase) { page(c, "https://shop.example/login", pass) }, want: "w7:0.1"},
		"a frame has a field with that name": {set: func(c fillCase) {
			page(c, "https://shop.example/login", pass)
			c.forms.Forms = append(c.forms.Forms, deviceapi.WebForm{Frame: true, Fields: []deviceapi.WebField{pass}})
		}, why: "another site"},
		"a subdomain":           {set: func(c fillCase) { page(c, "https://login.shop.example/", pass) }, why: "not shop.example"},
		"a look-alike domain":   {set: func(c fillCase) { page(c, "https://shop.example.evil.com/", pass) }, why: "not shop.example"},
		"a user in the address": {set: func(c fillCase) { page(c, "https://shop.example@evil.com/", pass) }, why: "not shop.example"},
		"plain http":            {set: func(c fillCase) { page(c, "http://shop.example/", pass) }, why: "not shop.example"},
		"another port":          {set: func(c fillCase) { page(c, "https://shop.example:8443/", pass) }, why: "not shop.example"},
		"the page moved on": {set: func(c fillCase) {
			page(c, "https://shop.example/", pass)
			c.forms.URL = "https://evil.com/"
		}, why: "not shop.example"},
		"another browser window": {set: func(c fillCase) {
			page(c, "https://shop.example/", pass)
			(*c.pages)[0].WindowID = 8
		}, why: "cannot tell which page"},
		"two pages": {set: func(c fillCase) {
			page(c, "https://shop.example/", pass)
			*c.pages = append(*c.pages, (*c.pages)[0])
		}, why: "cannot tell which page"},
		"a field in a frame": {set: func(c fillCase) {
			page(c, "https://shop.example/")
			c.forms.Forms = append(c.forms.Forms, deviceapi.WebForm{Frame: true, Fields: []deviceapi.WebField{pass}})
		}, why: "another site inside"},
		"a frame with the same id": {set: func(c fillCase) {
			page(c, "https://shop.example/", pass)
			c.st.Windows[0].Nodes = append(c.st.Windows[0].Nodes, input("w7:0.2", "pass", true, false))
		}, why: "another site inside"},
		"a nameless field beside a frame": {set: func(c fillCase) {
			x := pass
			x.ID = ""
			page(c, "https://shop.example/", x)
			c.st.Windows[0].Nodes[1].ID = ""
			c.st.Windows[0].Nodes = append(c.st.Windows[0].Nodes, input("w7:0.2", "", true, false))
		}, why: "another site inside"},
		"the address bar": {set: func(c fillCase) {
			page(c, "https://shop.example/", pass)
			c.t.Kind = signin.KindLogin
			c.st.Windows[0].Nodes[0].Focused, c.st.Windows[0].Nodes[1].Focused = true, false
		}, why: "no text field"},
		"the site in another app": {set: func(c fillCase) {
			page(c, "https://shop.example/", pass)
			c.st.Tasks[0].Package = evilApp
		}, why: "not in front"},
	} {
		t.Run(name, func(t *testing.T) {
			ad, dev := startedPhone(t)
			var pages []deviceapi.WebPage
			var forms deviceapi.WebForms
			opened := false
			typing := signin.Typing{Kind: signin.KindPassword, Place: signin.Place{App: shopApp, Signers: []string{shopCert}}, Display: new(0), Value: func() (string, error) { opened = true; return typedOne, nil }}
			dev.Update(func(st *deviceapitest.State) {
				shopPhone(st)
				if tc.set != nil {
					tc.set(fillCase{st, &typing, &pages, &forms})
				}
			})
			dev.Handle("web.pages", func(*deviceapitest.Call) (any, error) { return map[string]any{"pages": pages}, nil })
			dev.Handle("web.forms", func(*deviceapitest.Call) (any, error) { return forms, nil })
			var acts []deviceapi.ActRequest
			dev.Handle("ui.act", func(c *deviceapitest.Call) (any, error) {
				var r deviceapi.ActRequest
				_ = json.Unmarshal(c.Params, &r)
				acts = append(acts, r)
				return deviceapi.ActResult{Ref: r.Ref}, nil
			})
			_, err := signInPhone{ad}.Type(t.Context(), typing)
			if tc.want != "" {
				if err != nil || len(acts) != 1 || acts[0].Ref != tc.want || acts[0].Value != typedOne || acts[0].Action != "setText" {
					t.Fatalf("%v %+v", err, acts)
				}
				for _, m := range []string{"ui.commit", "input.text", "clipboard.set"} {
					if slices.Contains(dev.Calls(), m) {
						t.Fatalf("typed through %s", m)
					}
				}
				return
			}
			if !errors.Is(err, signin.ErrRefused) || !strings.Contains(err.Error(), tc.why) {
				t.Fatalf("got %v, want %q", err, tc.why)
			}
			if len(acts) != 0 || opened {
				t.Fatalf("typed %+v, opened %v", acts, opened)
			}
		})
	}
}

func TestFillRace(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	dev.Update(shopPhone)
	dev.Handle("ui.act", func(c *deviceapitest.Call) (any, error) {
		if !strings.Contains(string(c.Params), `"ref":"w1:0.1"`) {
			t.Errorf("typed into whatever is there: %s", c.Params)
		}
		return nil, &deviceapi.Error{Code: "not_found", Message: "no " + string(c.Params)}
	})
	typing := signin.Typing{Kind: signin.KindPassword, Place: signin.Place{App: shopApp, Signers: []string{shopCert}}, Value: func() (string, error) {
		dev.Update(func(st *deviceapitest.State) {
			st.Tasks[0].Package = evilApp
			st.Windows = []deviceapi.Window{inFrontWindow(2, evilApp, input("w2:0.1", "password", true, true))}
		})
		return typedOne, nil
	}}
	_, err := signInPhone{ad}.Type(t.Context(), typing)
	if !errors.Is(err, signin.ErrRefused) || strings.Contains(err.Error(), typedOne) {
		t.Fatalf("got %v", err)
	}
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return deviceapi.ActResult{}, nil })
	dev.Update(shopPhone)
	moved, err := signInPhone{ad}.Type(t.Context(), typing)
	if err != nil || !moved {
		t.Fatalf("an app that came to the front while typing went unnoticed: %v %v", moved, err)
	}
}

func TestSignInPhoneApp(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	dev.Update(shopPhone)
	p := signInPhone{ad}
	if label, signers, err := p.App(t.Context(), shopApp); err != nil || label != "Shop" || !slices.Equal(signers, []string{shopCert}) {
		t.Fatalf("%q %v %v", label, signers, err)
	}
	if _, _, err := p.App(t.Context(), "com.example.missing"); !errors.Is(err, signin.ErrRefused) {
		t.Fatalf("missing: %v", err)
	}
	dev.Update(func(st *deviceapitest.State) { st.Packages[0].Signers = nil })
	if _, _, err := p.App(t.Context(), shopApp); !errors.Is(err, signin.ErrRefused) {
		t.Fatalf("unsigned: %v", err)
	}
}
