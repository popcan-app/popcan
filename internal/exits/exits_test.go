package exits

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
)

func TestCheck(t *testing.T) {
	ok := []Spec{{ID: "wg-home", Kind: KindWireGuard, Reconnect: 10 * time.Second}, {ID: "nl-1", Kind: KindWireGuard}, {ID: "ovpn-1", Kind: KindOpenVPN}}
	if err := Check(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]Spec{
		"direct":    {{ID: "direct", Kind: KindWireGuard}},
		"block":     {{ID: "block", Kind: KindWireGuard}},
		"dup":       {{ID: "a", Kind: KindWireGuard}, {ID: "a", Kind: KindWireGuard}},
		"kind":      {{ID: "a", Kind: "ipsec"}},
		"id":        {{ID: "A!", Kind: KindWireGuard}},
		"reconnect": {{ID: "a", Kind: KindWireGuard, Reconnect: time.Hour}},
		"many":      make([]Spec, MaxExits+1),
		"same key": {
			{ID: "a", Kind: KindWireGuard, WireGuard: routing.WireGuard{PrivateKey: "k"}},
			{ID: "b", Kind: KindWireGuard, WireGuard: routing.WireGuard{PrivateKey: "k"}},
		},
	} {
		if err := Check(bad); !errors.Is(err, ErrSpec) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestSpecNeverPrintsKeys(t *testing.T) {
	s := Spec{
		ID: "wg-home", Kind: KindWireGuard, WireGuard: routing.WireGuard{PrivateKey: "secret-key", PresharedKey: "secret-psk"},
		OpenVPN: routing.OpenVPN{Key: "secret-ovpn-key", TLSAuth: "secret-ta"}, Login: Login{Username: "secret-user", Password: "secret-pass"},
	}
	for _, out := range []string{fmt.Sprint(s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s), s.LogValue().String()} {
		if strings.Contains(out, "secret") {
			t.Fatalf("key printed: %s", out)
		}
	}
}
