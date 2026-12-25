package calls

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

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
			if got := e.svc.reachFrom(t.Context(), c.host); !slices.Equal(got, c.want) {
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

func TestTheSoundIsCheckedWithoutACall(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	status, body := e.a.Do(http.MethodPost, "/api/v1/calls/sound-check", `{"sdp":"offer"}`)
	if status != http.StatusOK || !strings.Contains(body, `"sdp":"answer-for-offer"`) {
		t.Fatalf("%d %s", status, body)
	}
	first := <-e.soft.legs
	if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/sound-check", `{"sdp":"offer"}`); status != http.StatusOK {
		t.Fatal(status)
	}
	ended(t, "the leg of the check before", first.peer)
	second := <-e.soft.legs
	if isDone(second.peer.Done()) {
		t.Fatal("the new check ended with the old one")
	}
	_ = second.Hangup(t.Context())
	if !slices.Equal(e.soft.at, addrs("127.0.0.1")) {
		t.Fatal(e.soft.at)
	}
	e.svc.soundWait = 50 * time.Millisecond
	if _, err := e.svc.CheckSound(t.Context(), "192.0.2.4", "offer"); err != nil {
		t.Fatal(err)
	}
	ended(t, "a check nobody closes", (<-e.soft.legs).peer)
	e.soft.fail = voice.ErrFailed
	for _, b := range []string{`{"sdp":"offer"}`, `{"sdp":""}`, `{}`} {
		if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/sound-check", b); status != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", b, status)
		}
	}
	if len(e.svc.calls()) != 0 || len(e.phone.dialed()) != 0 {
		t.Fatal("a check made a call")
	}
}
