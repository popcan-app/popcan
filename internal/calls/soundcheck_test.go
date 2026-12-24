package calls

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func addrs(s ...string) []netip.Addr {
	var out []netip.Addr
	for _, a := range s {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

func (e *env) names(byHost map[string][]netip.Addr) {
	e.svc.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if a := byHost[host]; a != nil {
			return slices.Clone(a), nil
		}
		return nil, errors.New("no such host")
	}
}

func TestTheBrowserLearnsWhereTheSoundPortIs(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		host, public, origin string
		want                 []netip.Addr
	}{
		"an address":               {host: "192.0.2.4", want: addrs("192.0.2.4")},
		"a name, IPv4 first":       {host: "panel.example.com", want: addrs("192.0.2.5", "2001:db8::5")},
		"the public address too":   {host: "192.0.2.4", origin: "https://panel.example.com:8443", want: addrs("192.0.2.4", "192.0.2.5", "2001:db8::5")},
		"what the owner set alone": {host: "192.0.2.4", public: "voip.example.com", origin: "https://panel.example.com", want: addrs("192.0.2.6")},
		"an unknown name":          {host: "nowhere.example.com"},
		"no name at all":           {host: "a b\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			e.names(map[string][]netip.Addr{"panel.example.com": addrs("2001:db8::5", "::ffff:192.0.2.5"), "voip.example.com": addrs("192.0.2.6")})
			e.set.set(KeyPublic, c.public)
			e.set.set(keyOrigin, c.origin)
			if got := e.svc.reach(t.Context(), &Panel{host: c.host}); !slices.Equal(got, c.want) {
				t.Fatalf("%v, want %v", got, c.want)
			}
		})
	}
}

func TestProvidersKeepTheLastKnownAddress(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.names(map[string][]netip.Addr{"voip.example.com": addrs("192.0.2.6")})
	e.set.set(KeyPublic, "voip.example.com")
	want := voice.Media{PublicIP: netip.MustParseAddr("192.0.2.6")}
	if got := e.svc.media(t.Context()); got != want {
		t.Fatal(got)
	}
	e.names(map[string][]netip.Addr{"voip.example.com": addrs("192.0.2.3", "192.0.2.6")})
	if got := e.svc.media(t.Context()); got != want {
		t.Fatal("another order of the same addresses changed the configuration")
	}
	e.names(nil)
	if got := e.svc.media(t.Context()); got != want {
		t.Fatal("a failed lookup lost the address")
	}
	e.set.set(KeyPublic, "other.example.com")
	if got := e.svc.media(t.Context()); got.PublicIP.IsValid() {
		t.Fatal("the address of another name is still used")
	}
}

func TestAPanelChecksItsSound(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.soft.slow = true
	p, err := e.svc.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer e.svc.Detach(p)
	p.host = "192.0.2.4"
	<-p.Out()
	next := func() (m PanelOut) {
		if err := json.Unmarshal(<-p.Out(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	ask := func() { e.svc.Handle(t.Context(), p, []byte(`{"type":"check","sdp":"offer"}`)) }

	ask()
	if m := next(); m.Type != "answer" || m.Call != checkID || m.SDP != "answer-for-offer" {
		t.Fatalf("%+v", m)
	}
	ask()
	if m := next(); m.Type != "error" || m.Code != "taken" {
		t.Fatalf("two checks at once: %+v", m)
	}
	leg := <-e.soft.legs
	close(leg.ready)
	if m := next(); m.Type != "checked" || m.Code != "ok" {
		t.Fatalf("%+v", m)
	}
	ended(t, "the leg of the check", leg.peer)
	if !slices.Equal(e.soft.at, addrs("192.0.2.4")) {
		t.Fatal(e.soft.at)
	}

	ask()
	next()
	_ = (<-e.soft.legs).Hangup(t.Context())
	if m := next(); m.Type != "checked" || m.Code != "media" {
		t.Fatalf("%+v", m)
	}
	e.soft.fail = voice.ErrFailed
	ask()
	if m := next(); m.Type != "checked" || m.Code != "failed" {
		t.Fatalf("%+v", m)
	}
	e.svc.Handle(t.Context(), p, []byte(`{"type":"check"}`))
	if m := next(); m.Code != "invalid" {
		t.Fatalf("%+v", m)
	}
	if len(e.svc.Live(nil)) != 0 || len(e.phone.dialed()) != 0 {
		t.Fatal("a check made a call")
	}
}
