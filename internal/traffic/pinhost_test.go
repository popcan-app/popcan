package traffic

import (
	"strconv"
	"testing"
	"time"
)

func TestPinHost(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ host, dst, want string }{
		{"Shop.Example.", "192.0.2.1:443", "shop.example"},
		{"", "192.0.2.1:443", "192.0.2.1"},
		{"", "[2001:DB8::1]:443", "2001:db8::1"},
		{"", "[::ffff:192.0.2.1]:443", "192.0.2.1"},
		{"a b", "192.0.2.1:443", "192.0.2.1"},
		{"my_shop.example", "192.0.2.1:443", "192.0.2.1"},
		{"2001:DB8::1", "", "2001:db8::1"},
		{"a..b", "", ""},
		{"", "", ""},
		{"", "nowhere:443", ""},
	} {
		if got := PinHost(c.host, c.dst); got != c.want {
			t.Errorf("PinHost(%q, %q) = %q, want %q", c.host, c.dst, got, c.want)
		}
	}
}

func FuzzPinHost(f *testing.F) {
	f.Add("Shop.Example.", "192.0.2.1:443")
	f.Add("", "[2001:db8::1%eth0]:443")
	f.Fuzz(func(t *testing.T, host, dst string) {
		h := PinHost(host, dst)
		if len(h) > 253 || h != "" && PinHost(h, "") != h {
			t.Fatalf("%q is not stable", h)
		}
	})
}

func TestPinningKeepsOneNamePerHost(t *testing.T) {
	t.Parallel()
	c := newClock()
	p := NewPinning(c.now)
	p.Alert("app.a", "Shop.Example", 48)
	if !p.Closed("app.a", "shop.example.") || p.Reason("app.a", "SHOP.example") != ReasonPinned {
		t.Fatalf("%+v", p.List())
	}
	for range 3 {
		if p.Alert("app.a", "", 48) || p.Closed("app.a", "a/b") {
			t.Fatal("pinned without a host")
		}
	}
	p.Upstream("app.a", "api.example")
	p.Upstream("app.a", "api.example")
	if p.Reason("app.a", "api.example") != ReasonUpstream || p.Reason("app.b", "api.example") != "" {
		t.Fatalf("%+v", p.List())
	}
	pol := NewPolicies(c.now, p)
	pol.SetDefault(Always)
	if d := pol.Decide("app.a", "api.example"); d.Decrypt || d.Reason != ReasonUpstream {
		t.Fatalf("%+v", d)
	}
	p.Forget("app.a", "Shop.Example.")
	if p.Pinned("app.a", "shop.example") {
		t.Fatal("not forgotten")
	}
}

func TestAFullListDropsTheOldestPin(t *testing.T) {
	t.Parallel()
	c := newClock()
	p := NewPinning(c.now)
	for i := range pinCap + 1 {
		h := "h" + strconv.Itoa(i) + ".example"
		p.Closed("app.a", h)
		p.Closed("app.a", h)
		c.add(time.Second)
	}
	if len(p.List()) != pinCap || p.Pinned("app.a", "h0.example") || !p.Pinned("app.a", "h"+strconv.Itoa(pinCap)+".example") {
		t.Fatal(len(p.List()))
	}
}

func TestAPinStruckAgainIsTheNewest(t *testing.T) {
	t.Parallel()
	c := newClock()
	p := NewPinning(c.now)
	for range 2 {
		p.Closed("app.a", "a.example")
	}
	c.add(time.Hour)
	if !p.Upstream("app.a", "a.example") {
		t.Fatal("no longer pinned")
	}
	if l := p.List(); len(l) != 1 || !l[0].Since.Equal(c.now()) || l[0].Reason != ReasonUpstream {
		t.Fatalf("%+v", l)
	}
}
