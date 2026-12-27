package linkopen

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/signals"
)

type links struct {
	l      signals.ClaimedLink
	opened int
}

func (f *links) Link(context.Context, string, signals.Access, string) (signals.ClaimedLink, error) {
	return f.l, nil
}

func (f *links) AskedAboutLink(_ context.Context, _ signals.ClaimedLink, ask string) error {
	f.l.Ask = ask
	return nil
}

func (f *links) OpenLink(context.Context, string, signals.ClaimedLink) error {
	f.opened++
	f.l.Opened, f.l.Strayed, f.l.Ask = true, "", ""
	return nil
}

func (f *links) LinkStrayed(_ context.Context, _ string, _ signals.ClaimedLink, site string) error {
	f.l.Strayed = site
	return nil
}

type web struct {
	agenttools.WebContent
	went  []string
	ends  string
	after string
	fail  error
}

func (w *web) Pages(context.Context, *int) ([]agenttools.WebPage, error) {
	if w.after != "" && len(w.went) > 0 {
		return []agenttools.WebPage{{ID: "p1", Kind: "chromium", URL: w.after}}, nil
	}
	return []agenttools.WebPage{{ID: "p1", Kind: "chromium"}}, nil
}

func (w *web) OpenBrowser(context.Context, int, agenttools.Session) (string, bool, error) {
	return "p1", true, w.fail
}

func (w *web) Navigate(_ context.Context, _ int, page, to string) (agenttools.Navigation, error) {
	w.went = append(w.went, to)
	if w.fail != nil {
		return agenttools.Navigation{}, w.fail
	}
	end := to
	if w.ends != "" {
		end = w.ends
	}
	return agenttools.Navigation{ID: page, URL: end, Loaded: true}, nil
}

type owner struct {
	status string
	asked  []string
}

func (o *owner) Ask(_ context.Context, _, title, body string) (asks.Ask, error) {
	o.asked = append(o.asked, title+"\n"+body)
	o.status = asks.StatusPending
	return asks.Ask{ID: "ask_1", Status: o.status}, nil
}

func (o *owner) Get(context.Context, string) (asks.Ask, error) {
	return asks.Ask{ID: "ask_1", Status: o.status}, nil
}

const link = "https://shop.example/verify?t=topsecret1"

func setup(l signals.ClaimedLink) (*links, *web, *owner, Opener, *[]string) {
	if l.URL == "" {
		l.URL = link
	}
	u, _ := url.Parse(l.URL)
	l.ID, l.Site = "sg_1", msgscan.Site(u.Hostname())
	f, w, hidden := &links{l: l}, &web{}, &[]string{}
	return f, w, &owner{}, Opener{
		Links: f, Web: w, After: time.Millisecond, Hide: func(v []string) { *hidden = append(*hidden, v...) },
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			switch host {
			case "home.example":
				return []netip.Addr{netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("192.168.1.1")}, nil
			case "gone.example":
				return nil, errors.New("no such host")
			}
			return []netip.Addr{netip.MustParseAddr("203.0.113.5")}, nil
		},
	}, hidden
}

func open(t *testing.T, o Opener, a Asker) Answer {
	t.Helper()
	got, err := o.Open(t.Context(), Request{Work: "wk_a", ID: "sg_1", Asker: a})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Next+got.Site+got.Ended, "secret") {
		t.Fatalf("the address came out: %+v", got)
	}
	return got
}

func TestALinkOfTheTasksSiteOpensOnce(t *testing.T) {
	f, w, own, o, hidden := setup(signals.ClaimedLink{Sites: []string{"shop.example"}})
	if got := open(t, o, own); got.Status != StatusOpened || got.Page != "p1" || got.Site != "shop.example" {
		t.Fatalf("%+v", got)
	}
	if !slices.Equal(w.went, []string{link}) || f.opened != 1 || !slices.Equal(*hidden, []string{"topsecret1"}) || len(own.asked) != 0 {
		t.Fatalf("%v %d %v %v", w.went, f.opened, *hidden, own.asked)
	}
	if _, err := o.Open(t.Context(), Request{Work: "wk_a", ID: "sg_1", Asker: own}); !errors.Is(err, signals.ErrOpened) || len(w.went) != 1 {
		t.Fatalf("again: %v %v", err, w.went)
	}
}

func TestLinksThatNeverOpen(t *testing.T) {
	all := []string{"shop.example", "home.example", "gone.example", "192.168.1.1", "127.0.0.1", "::1", "localhost", "box.local", "router", "127.1", "0x7f.1", "2130706433", "169.254.169.254"}
	for _, u := range []string{
		"http://shop.example/verify?t=topsecret1", "https://me:pw@shop.example/verify", "https://192.168.1.1/confirm", "https://127.0.0.1:8080/confirm", "https://[::1]/confirm", "https://[::ffff:10.0.0.1]/confirm",
		"https://localhost/confirm", "https://box.local/confirm", "https://router/confirm", "https://127.1/confirm", "https://0x7f.1/confirm", "https://2130706433/confirm", "https://169.254.169.254/latest",
		"https://home.example/confirm", "https://gone.example/confirm",
	} {
		f, w, own, o, _ := setup(signals.ClaimedLink{URL: u, Sites: all, Exact: true})
		if got := open(t, o, own); got.Status != StatusRefused || len(w.went) != 0 || f.opened != 0 || len(own.asked) != 0 {
			t.Errorf("%s: %+v %v", u, got, w.went)
		}
	}
}

func TestALinkToAnotherSiteNeedsAnAddressOfTheTask(t *testing.T) {
	const tracked = "https://click.example.net/ls/topsecret1"
	_, w, own, o, _ := setup(signals.ClaimedLink{URL: tracked, Sites: []string{"shop.example"}})
	if got := open(t, o, own); got.Status != StatusRefused || len(w.went) != 0 {
		t.Fatalf("%+v", got)
	}
	_, w, own, o, _ = setup(signals.ClaimedLink{URL: tracked, Sites: []string{"shop.example"}, Exact: true})
	w.ends = "https://www.shop.example/welcome"
	if got := open(t, o, own); got.Status != StatusOpened || !slices.Equal(w.went, []string{tracked}) {
		t.Fatalf("%+v %v", got, w.went)
	}
	_, w, own, o, _ = setup(signals.ClaimedLink{})
	if got := open(t, o, own); got.Status != StatusRefused || len(w.went) != 0 {
		t.Fatalf("a task that knows no site: %+v", got)
	}
}

func TestALinkThatEndsElsewhereIsClosedAndAsked(t *testing.T) {
	for name, set := range map[string]func(w *web){
		"by a redirect":   func(w *web) { w.ends = "https://evil.example/in" },
		"by itself after": func(w *web) { w.after = "https://evil.example/in" },
	} {
		t.Run(name, func(t *testing.T) {
			f, w, own, o, _ := setup(signals.ClaimedLink{Sites: []string{"shop.example"}})
			set(w)
			got := open(t, o, own)
			if got.Status != StatusWaiting || got.Ended != "evil.example" || got.Ask != "ask_1" || !slices.Equal(w.went, []string{link, blank}) {
				t.Fatalf("%+v %v", got, w.went)
			}
			if len(own.asked) != 1 || !strings.Contains(own.asked[0], "evil.example") || strings.Contains(own.asked[0], "topsecret1") {
				t.Fatalf("%q", own.asked)
			}
			if got = open(t, o, own); got.Status != StatusWaiting || len(w.went) != 2 {
				t.Fatalf("before the answer: %+v", got)
			}
			own.status = asks.StatusDenied
			if got = open(t, o, own); got.Status != StatusRefused || len(w.went) != 2 || len(own.asked) != 1 {
				t.Fatalf("after a no: %+v", got)
			}
			own.status = asks.StatusAllowed
			if got = open(t, o, own); got.Status != StatusOpened || f.opened != 2 || !slices.Equal(w.went, []string{link, blank, link}) {
				t.Fatalf("after a yes: %+v %v", got, w.went)
			}
		})
	}
}

func TestALinkThatEndsNowhereGoodIsClosed(t *testing.T) {
	for _, end := range []string{"http://shop.example/welcome", "https://192.168.1.1/admin", "https://home.example/", "chrome-error://chromewebdata/", "about:blank"} {
		_, w, own, o, _ := setup(signals.ClaimedLink{Sites: []string{"shop.example", "192.168.1.1", "home.example"}})
		w.ends = end
		if got := open(t, o, own); got.Status != StatusClosed || !slices.Equal(w.went, []string{link, blank}) || len(own.asked) != 0 {
			t.Errorf("%s: %+v %v", end, got, w.went)
		}
	}
	f, w, own, o, _ := setup(signals.ClaimedLink{Sites: []string{"shop.example"}})
	w.fail = agenttools.ErrUnavailable
	if got := open(t, o, own); got.Status != StatusClosed || f.opened != 1 {
		t.Fatalf("a page that did not load: %+v", got)
	}
}

func TestTheOwnerDecidesAboutDangerousLinks(t *testing.T) {
	for risk, title := range riskTitles {
		f, w, own, o, _ := setup(signals.ClaimedLink{Sites: []string{"shop.example"}, Exact: true, Risk: risk, From: "Shop", Excerpt: "Click <link>", Lure: true})
		if got := open(t, o, nil); got.Status != StatusRefused || len(w.went) != 0 {
			t.Errorf("%s with nobody to ask: %+v", risk, got)
		}
		if got := open(t, o, own); got.Status != StatusWaiting || got.Ask != "ask_1" || len(w.went) != 0 || f.opened != 0 {
			t.Errorf("%s: %+v", risk, got)
		}
		if len(own.asked) != 1 || !strings.HasPrefix(own.asked[0], title) || !strings.Contains(own.asked[0], "shop.example") || !strings.Contains(own.asked[0], "phishing") {
			t.Errorf("%s: %q", risk, own.asked)
		}
		own.status = asks.StatusExpired
		if got := open(t, o, own); got.Status != StatusWaiting || len(own.asked) != 2 {
			t.Errorf("%s after nobody answered: %+v", risk, got)
		}
		own.status = asks.StatusAllowed
		if got := open(t, o, own); got.Status != StatusOpened || f.opened != 1 {
			t.Errorf("%s after a yes: %+v", risk, got)
		}
	}
}

func TestSecrets(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.example/reset/Ab12Cd34Ef/confirm?email=me1@example.com&lang=en&k=abcdefghijklmnopqrstuv": "Ab12Cd34Ef abcdefghijklmnopqrstuv",
		"https://a.example/#/verify?token=ab12cd34":                                                         "ab12cd34",
		"https://a.example/c/Zq81x":                                                                         "/c/Zq81x",
	} {
		u, _ := url.Parse(in)
		got := strings.Join(secrets(u), " ")
		if got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestTheOwnerOpensOnlyPublicHTTPS(t *testing.T) {
	public := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "home.example" {
			return []netip.Addr{netip.MustParseAddr("192.168.1.5")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}
	for name, tc := range map[string]struct {
		link, ends string
		went       []string
		want       error
	}{
		"opens":            {link: "https://shop.example/verify?t=1", went: []string{"https://shop.example/verify?t=1"}},
		"another site":     {link: "https://shop.example/v", ends: "https://account.example/", went: []string{"https://shop.example/v"}},
		"no https":         {link: "http://shop.example/v", want: ErrRefused},
		"credentials":      {link: "https://a:b@shop.example/v", want: ErrRefused},
		"home":             {link: "https://home.example/v", want: ErrRefused},
		"local name":       {link: "https://router.local/v", want: ErrRefused},
		"another scheme":   {link: "intent://shop.example", want: ErrRefused},
		"ends at home":     {link: "https://shop.example/v", ends: "https://192.168.1.5/", went: []string{"https://shop.example/v", blank}, want: ErrRefused},
		"ends without tls": {link: "https://shop.example/v", ends: "http://shop.example/", went: []string{"https://shop.example/v", blank}, want: ErrRefused},
	} {
		w := &web{ends: tc.ends}
		o := Opener{Web: w, Lookup: public, After: time.Millisecond}
		if err := o.OpenFor(t.Context(), 0, tc.link); !errors.Is(err, tc.want) || !slices.Equal(w.went, tc.went) {
			t.Errorf("%s: %v, went %v", name, err, w.went)
		}
	}
}

type brokenPage struct{ *web }

func (brokenPage) OpenBrowser(context.Context, int, agenttools.Session) (string, bool, error) {
	return "p1", true, nil
}

func TestAPageTheOwnerOpenedIsLeftWhenItFails(t *testing.T) {
	_, w, _, o, _ := setup(signals.ClaimedLink{})
	w.fail, o.Web = errors.New("broken"), brokenPage{w}
	if err := o.OpenFor(t.Context(), 0, link); !errors.Is(err, w.fail) || !slices.Equal(w.went, []string{link, blank}) {
		t.Fatal(err, w.went)
	}
}
