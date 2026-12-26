package link

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// overIPv6 is what UDP can carry on a line of 1280 bytes.
const overIPv6 = 1280 - 40 - 8

func TestALineOf1280BytesCarriesEverything(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	w.net.Largest(overIPv6)
	c := w.dial()
	said(t, c, 10_000)
	w.known()
	if s := w.helper.State(); s.Small || s.Way != UDP {
		t.Fatalf("%+v", s)
	}
}

func TestALineForSmallPacketsOnlyDoesNotCountAsConnected(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, false)
	w.net.Largest(overIPv6 - 1)
	until(t, "the helper notices", func() bool { return w.helper.State().Small })
	until(t, "the main machine notices", func() bool { s, _ := w.main.State(w.joined.Machine); return s.Small })
	if s, _ := w.main.State(w.joined.Machine); !s.Away(time.Now()) {
		t.Fatalf("%+v", s)
	}
	if _, err := w.main.Dial(t.Context(), netip.AddrPortFrom(w.joined.Address, wire.PortOrders)); !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
	w.net.Largest(0)
	w.known()
	until(t, "the helper is content", func() bool { return !w.helper.State().Small })
	said(t, w.dial(), 1000)
}

func TestAWayForSmallPacketsOnlyIsLeft(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	c := w.dial()
	said(t, c, 1000)
	until(t, "UDP carries", func() bool { return w.way() == UDP })
	w.net.Largest(overIPv6 - 1)
	said(t, c, 1000)
	until(t, "the WebSocket carries", func() bool { return w.way() == Web })
	for end := time.Now().Add(slow * 2 * time.Second); time.Now().Before(end); {
		said(t, c, 100)
		if w.way() != Web {
			t.Fatal("the way changed to one that loses large packets")
		}
	}
	w.net.Largest(0)
	until(t, "UDP is back", func() bool { said(t, c, 1); return w.way() == UDP })
	said(t, c, 1000)
}
