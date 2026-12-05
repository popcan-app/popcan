package exits

import (
	"errors"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	ok := []Spec{{ID: "wg-home", Kind: KindWireGuard, Reconnect: 10 * time.Second}, {ID: "nl-1", Kind: KindWireGuard}}
	if err := Check(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]Spec{
		"direct":    {{ID: "direct", Kind: KindWireGuard}},
		"block":     {{ID: "block", Kind: KindWireGuard}},
		"dup":       {{ID: "a", Kind: KindWireGuard}, {ID: "a", Kind: KindWireGuard}},
		"kind":      {{ID: "a", Kind: "openvpn"}},
		"id":        {{ID: "A!", Kind: KindWireGuard}},
		"reconnect": {{ID: "a", Kind: KindWireGuard, Reconnect: time.Hour}},
		"many":      make([]Spec, MaxExits+1),
	} {
		if err := Check(bad); !errors.Is(err, ErrSpec) {
			t.Errorf("%s accepted", name)
		}
	}
}
