package sketch

import (
	"fmt"
	"strings"
	"testing"
)

func TestAShapeThatDoesNotFitKeepsItsOuterFields(t *testing.T) {
	t.Parallel()
	var inner []string
	for i := range 30 {
		inner = append(inner, fmt.Sprintf(`"field%02d":"a longer sample value %d"`, i, i))
	}
	item := "{" + strings.Join(inner, ",") + "}"
	p := Part{ContentType: "application/json", Body: []byte(`{"data":{"archive":[` + item + `,` + item + `],"balance":12,"coupons":[` + item + `],"zone":{"name":"west"}}}`)}
	out := Of(p, Options{Samples: true, Max: 400}).Text
	for _, want := range []string{"archive: [2×{field00", "balance: 12", "coupons: [1×{field00", `zone: {name: "west"}`} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing: %s", want, out)
		}
	}
	for _, size := range []int{40, 60, 100, 200, 400, 1200} {
		if out := Of(p, Options{Samples: true, Max: size}).Text; len(out) > size {
			t.Errorf("%d bytes for %d: %s", len(out), size, out)
		}
	}
}

func TestNearNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		pattern, name string
		near          bool
	}{
		{`(?i)\bbalance\b`, "loyaltyBalance", true},
		{`cupon`, "coupons", true},
		{`purchase_history`, "history", true},
		{`[0-9]{13}`, "number", false},
		{`GL-48213`, "total", false},
		{`zebra`, "orders", false},
		{``, "orders", false},
	} {
		if got := Near(Words(c.pattern), c.name) > 0; got != c.near {
			t.Errorf("%q and %q: %v", c.pattern, c.name, got)
		}
	}
	v, _ := parseJSON([]byte(`{"items":[{"id":1},{"price":2,"accessToken":"x"}],"a b":null}`))
	if got := fmt.Sprint(Fields(v)); got != `[{a b $["a b"] } {items $.items } {id $.items[0].id 1} {price $.items[0].price 2}]` {
		t.Error(got)
	}
}
