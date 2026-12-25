package netdata

import (
	"bytes"
	"net/netip"
	"testing"
)

func TestBlocklistMatch(t *testing.T) {
	b, err := ParseBlocklist("ads", []byte("ads.example\nb.ads.example\nother.example\n"))
	if err != nil || b.Len() != 3 {
		t.Fatal(b, err)
	}
	for name, want := range map[string]bool{"ads.example": true, "x.y.ads.example": true, "xads.example": false, "example": false, "other.example.net": false} {
		if b.Match(name) != want {
			t.Errorf("%s", name)
		}
	}
	if _, err := ParseBlocklist("ads", bytes.Repeat([]byte("a.example\n"), 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseBlocklist("ads", make([]byte, 33<<20)); err == nil {
		t.Fatal("oversized list accepted")
	}
	for _, bad := range []string{"b.example\na.example\n", "a.example", "a.example\na.example\n", "# c\na.example\n", "A.example\n"} {
		if _, err := ParseBlocklist("ads", []byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if (*Blocklist)(nil).Match("a.example") {
		t.Fatal("nil list matched")
	}
}

func FuzzBlocklist(f *testing.F) {
	f.Add([]byte("ads.example\nb.example\n"))
	f.Add([]byte("bad domain\n"))
	f.Fuzz(func(t *testing.T, body []byte) {
		b, err := ParseBlocklist("ads", body)
		if err != nil {
			return
		}
		for _, n := range b.names {
			if !b.Match(n) || !b.Match("sub."+n) {
				t.Fatal("listed name not matched")
			}
		}
	})
}

func FuzzProcOwner(f *testing.F) {
	f.Add([]byte("h\n 0: 0F02000A:D431 0C6433C6:01BB 01 0 0 0 10101 0 1\n"))
	f.Add([]byte("h\n 0: 00000000000000000000000000000000:D431 00000000000000000000000000000000:0000 07 0 0 0 10102\n"))
	peer := netip.MustParseAddrPort("10.0.2.15:54321")
	dst := netip.MustParseAddrPort("198.51.100.12:443")
	f.Fuzz(func(t *testing.T, b []byte) {
		var s sole
		procOwner(bytes.NewReader(b), peer, dst, &s)
		procOwner(bytes.NewReader(b), peer, netip.AddrPort{}, &s)
	})
}

func FuzzDiagParse(f *testing.F) {
	f.Add(make([]byte, 88))
	f.Add([]byte{16, 0, 0, 0, 3, 0, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0})
	peer := netip.MustParseAddrPort("10.0.2.15:54321")
	f.Fuzz(func(t *testing.T, b []byte) {
		var s sole
		_ = diagParse(b, 7, peer, &s)
		_ = diagParse(b, 0, netip.AddrPort{}, &s)
	})
}
