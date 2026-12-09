package iroh

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/contracts/relay"
)

func TestParseStatus(t *testing.T) {
	own := peerID(1)
	good := fmt.Sprintf(`{"addrs":["192.0.2.1:7","[2001:db8::1]:7"],"id":"%s","relay":"https://r.example.test/?a=1&b","v":3}`+"\n", own)
	st, err := parseStatus([]byte(good), own)
	if err != nil || len(st.Addrs) != 2 || st.Relay != "https://r.example.test/?a=1&b" {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err := parseStatus(fmt.Appendf(nil, `{"addrs":[],"id":"%s","relay":null,"v":3}`+"\n", own), own); err != nil || st.Relay != "" {
		t.Fatalf("%+v %v", st, err)
	}
	for name, bad := range map[string]string{
		"old version":  strings.Replace(good, `"v":3`, `"v":2`, 1),
		"another id":   strings.Replace(good, own.String(), peerID(2).String(), 1),
		"null addrs":   fmt.Sprintf(`{"addrs":null,"id":"%s","relay":null,"v":3}`+"\n", own),
		"bad addr":     strings.Replace(good, "192.0.2.1:7", "r.example.test:7", 1),
		"many addrs":   strings.Replace(good, `"192.0.2.1:7"`, strings.Repeat(`"192.0.2.1:7",`, 8)+`"192.0.2.1:7"`, 1),
		"relay spaces": strings.Replace(good, "https://r", "https://r ", 1),
		"extra key":    strings.Replace(good, `"v":3`, `"v":3,"x":1`, 1),
		"whitespace":   strings.Replace(good, `"v":3`, `"v": 3`, 1),
		"no newline":   strings.TrimSuffix(good, "\n"),
		"trailing":     good + good,
		"empty":        "",
	} {
		if _, err := parseStatus([]byte(bad), own); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseRefusals(t *testing.T) {
	for code, want := range map[string]error{"busy": ErrBusy, "dial": ErrUnreachable, "alpn": errALPN, "closed": ErrDown, "unknown": ErrProtocol, "new": ErrProtocol} {
		if _, err := parseHeader(fmt.Appendf(nil, `{"error":"%s"}`+"\n", code), ALPNJoin); !errors.Is(err, want) {
			t.Errorf("%s: %v", code, err)
		}
	}
}

func TestHeaderRefusesWeakKeys(t *testing.T) {
	for _, remote := range []string{strings.Repeat("0", 64), "01" + strings.Repeat("0", 62), strings.ToUpper(peerID(2).String())} {
		if _, err := parseHeader([]byte(head(ALPNJoin, remote)), ALPNJoin); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: %v", remote[:4], err)
		}
	}
}

func FuzzParseAnswers(f *testing.F) {
	own := peerID(1)
	f.Add(fmt.Appendf(nil, `{"addrs":["192.0.2.1:7"],"id":"%s","relay":"https://r.example.test","v":3}`+"\n", own))
	f.Add(fmt.Appendf(nil, `{"alpn":"popcan/join/1","remote":"%s","v":3}`+"\n", peerID(2)))
	f.Add([]byte(`{"alpns":["popcan/join/1"],"v":3}` + "\n"))
	f.Add([]byte(`{"error":"busy"}` + "\n"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if st, err := parseStatus(raw, own); err == nil && (len(st.Addrs) > MaxAddrs || len(st.Relay) > maxURL) {
			t.Fatal("caps")
		}
		if id, err := parseHeader(raw, ALPNJoin); err == nil && string(raw) != head(ALPNJoin, id.String()) {
			t.Fatal("not canonical")
		}
		if err := parseAllow(raw, []string{ALPNJoin}); err == nil && string(raw) != `{"alpns":["popcan/join/1"],"v":3}`+"\n" {
			t.Fatal("not canonical")
		}
		if line, err := readLine(strings.NewReader(string(raw))); err == nil && len(line) > MaxAnswer {
			t.Fatal("line cap")
		}
	})
}

func TestAllowItemsNameTheOnlyPeers(t *testing.T) {
	a, b := peerID(2), peerID(3)
	lo, hi := min(a.String(), b.String()), max(a.String(), b.String())
	if got := allowItem(ALPNMesh, []relay.EndpointID{a, b, a}); got != ALPNMesh+"="+lo+","+hi {
		t.Fatal(got)
	}
	if got := allowItem(ALPNJoin, nil); got != ALPNJoin {
		t.Fatal(got)
	}
	want := []string{ALPNJoin, ALPNMesh + "=" + a.String()}
	if err := parseAllow(fmt.Appendf(nil, `{"alpns":["%s","%s"],"v":3}`+"\n", want[0], want[1]), want); err != nil {
		t.Fatal(err)
	}
	if err := parseAllow(fmt.Appendf(nil, `{"alpns":["%s","%s"],"v":3}`+"\n", ALPNJoin, ALPNMesh), want); !errors.Is(err, ErrProtocol) {
		t.Fatalf("an unrestricted answer passed: %v", err)
	}
}

func TestListenRefusesBadPeers(t *testing.T) {
	r := setup(t)
	many := make([]relay.EndpointID, MaxPeers+1)
	for i := range many {
		many[i] = peerID(byte(i + 2))
	}
	for name, peers := range map[string][]relay.EndpointID{"weak": {{}}, "many": many} {
		if _, err := r.l.Listen(ALPNMesh, peers...); !errors.Is(err, ErrInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
