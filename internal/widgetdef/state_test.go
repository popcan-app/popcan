package widgetdef_test

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

var goodStates = []string{
	"state:open=true", "state:open=false", "state:open?toggle", "state:n=0", "state:n=-3.5", "state:n=1e-7", "state:n=1000000000000000", "state:n?step=0.000001",
	`state:tab="week"`, `state:tab=""`, "state:n?step=1", "state:n?step=-0.5&min=0", "state:n?step=5&max=10", "state:n?step=1&min=-2&max=8",
	`state:` + strings.Repeat("k", 32) + `="` + strings.Repeat("v", 64) + `"`,
}

var badStates = []string{
	"", "state:", "state:open", "state:=1", "state:1a=1", "state:a.b=1", "state:__proto__=1", "state:" + strings.Repeat("k", 33) + "=1",
	"state:a=", "state:a=null", "state:a={}", "state:a=[1]", "state:a= 1", "state:a=1 ", "state:a=01", "state:a=1.0", "state:a=1e3", "state:a=-0", "state:a=1e16", "state:a=NaN",
	`state:a="two words"`, `state:a="a\u0062"`, `state:a="<b>"`, `state:a="`, `state:a="` + strings.Repeat("v", 65) + `"`, `state:a="x"y"`,
	"state:a?", "state:a?Toggle", "state:a?toggle=1", "state:a?toggle&toggle", "state:a?step", "state:a?step=0", "state:a?step=1e-7", "state:a?step=-9e-7", "state:a?step=1&step=2", "state:a?min=1", "state:a?min=0&step=1",
	"state:a?step=1&max=3&min=1", "state:a?step=1&min=3&max=3", "state:a?step=1&min=", "state:a?step=1&", "state:a?step=1&by=2", "state:a?set=1", "open:/wallet", "State:a=1",
}

func TestStateTapsHaveOneSpelling(t *testing.T) {
	for _, s := range goodStates {
		got, err := widgetdef.ParseState(s)
		if err != nil || got.String() != s {
			t.Errorf("%s: %v %q", s, err, got.String())
		}
	}
	for _, s := range badStates {
		var se *widgetdef.StateError
		if got, err := widgetdef.ParseState(s); !errors.As(err, &se) || !errors.Is(err, widgetdef.ErrState) || got.Key != "" {
			t.Errorf("%s: %v %+v", s, err, got)
		}
	}
}

func TestInitialValuesAreChecked(t *testing.T) {
	got, err := widgetdef.ParseStates(json.RawMessage(`{"open":false,"n":2,"tab":"day"}`))
	if err != nil || !maps.Equal(got, widgetdef.States{"open": false, "n": 2.0, "tab": "day"}) {
		t.Fatalf("%v %+v", err, got)
	}
	for _, none := range []string{"", "null", "{}"} {
		if got, err := widgetdef.ParseStates(json.RawMessage(none)); err != nil || got != nil {
			t.Errorf("%s: %v %v", none, err, got)
		}
	}
	many := map[string]int{}
	for i := range widgetdef.MaxStates + 1 {
		many["k"+strings.Repeat("x", i)] = i
	}
	raw, _ := json.Marshal(many)
	for _, bad := range []string{`[]`, `{"a":null}`, `{"a":{}}`, `{"a b":1}`, `{"a":"two words"}`, `{"a":1e16}`, string(raw)} {
		if _, err := widgetdef.ParseStates(json.RawMessage(bad)); !errors.Is(err, widgetdef.ErrState) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func apply(t *testing.T, k widgetdef.Kept, taps ...string) widgetdef.Kept {
	t.Helper()
	for _, s := range taps {
		tap, err := widgetdef.ParseState(s)
		if err != nil {
			t.Fatal(s, err)
		}
		if k, _, err = k.Apply(tap); err != nil {
			t.Fatal(s, err)
		}
	}
	return k
}

func TestTapsChangeTheValueAsItIsNow(t *testing.T) {
	k := widgetdef.Kept{}.Declare(widgetdef.States{"open": true, "n": 1.0, "tab": "day"})
	for _, c := range []struct {
		taps []string
		key  string
		want any
	}{
		{[]string{"state:open?toggle"}, "open", false},
		{[]string{"state:open?toggle", "state:open?toggle"}, "open", true},
		{[]string{"state:n?step=1", "state:n?step=1", "state:n?step=1"}, "n", 4.0},
		{[]string{"state:n?step=5&max=4"}, "n", 4.0},
		{[]string{"state:n?step=-5&min=0"}, "n", 0.0},
		{[]string{"state:n?step=0.1", "state:n?step=0.2"}, "n", 1.3},
		{[]string{"state:n=9", "state:n?step=-1&max=5"}, "n", 5.0},
		{[]string{`state:tab="week"`}, "tab", "week"},
	} {
		if got := apply(t, k, c.taps...); got.Values[c.key] != c.want || len(got.Values) != 1 {
			t.Errorf("%v: %+v", c.taps, got.Values)
		}
	}
	if k.Values != nil {
		t.Fatal("a tap changed what it was given")
	}
	for s, want := range map[string]error{"state:n?step=1&max=1": widgetdef.ErrStateLimit, "state:n?step=-1&min=1": widgetdef.ErrStateLimit, "state:n?step=1&max=0": widgetdef.ErrStateLimit, "state:n?step=-1&min=20": widgetdef.ErrStateLimit, "state:gone=1": widgetdef.ErrState, "state:n=true": widgetdef.ErrState, "state:n?toggle": widgetdef.ErrState, "state:open?step=1": widgetdef.ErrState} {
		tap, _ := widgetdef.ParseState(s)
		if _, changed, err := k.Apply(tap); changed || !errors.Is(err, want) {
			t.Errorf("%s: %v %v", s, changed, err)
		}
	}
	tap, _ := widgetdef.ParseState("state:n=1")
	if _, changed, err := k.Apply(tap); changed || err != nil {
		t.Errorf("the value it has: %v %v", changed, err)
	}
}

func TestANewDrawingDropsKeysThatWentOrChangedType(t *testing.T) {
	k := apply(t, widgetdef.Kept{}.Declare(widgetdef.States{"open": false, "n": 1.0, "tab": "day"}), "state:open?toggle", "state:n=5", `state:tab="week"`)
	k = widgetdef.ReadKept(k.Encode())
	got := k.Declare(widgetdef.States{"open": 0.0, "n": 2.0})
	if !maps.Equal(got.Values, widgetdef.States{"n": 5.0}) || !maps.Equal(got.Initial, widgetdef.States{"open": 0.0, "n": 2.0}) {
		t.Fatalf("%+v", got)
	}
	if got := k.Declare(nil); got.Encode() != "" {
		t.Fatalf("%+v", got)
	}
	if got := widgetdef.ReadKept("{broken"); !got.IsZero() {
		t.Fatalf("%+v", got)
	}
}

func TestAFaceTakesStateTapsWhereItTakesLinks(t *testing.T) {
	ok := `{"title":"Cups","face":{"title":"Cups","rows":[{"title":"Week","action":"state:tab=\"week\""}],"buttons":[{"label":"More","action":"state:n?step=1&max=8"}]},"blocks":[{"type":"scroll","items":[{"id":"a","title":"A","action":"state:pick=\"a\""}]}]}`
	w, err := widgetdef.Parse(stored(t, ok))
	if err != nil {
		t.Fatal(err)
	}
	states := widgetdef.States{"tab": "day", "n": 0.0, "pick": ""}
	if err := states.CheckStates(widgetdef.Actions(w.Face, w.Blocks)); err != nil {
		t.Fatal(err)
	}
	if err := widgetdef.States(nil).CheckStates(widgetdef.Actions(w.Face, w.Blocks)); !errors.Is(err, widgetdef.ErrState) {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(ok, "step=1&max=8", "by=1", 1),
		strings.Replace(ok, `"label":"More",`, `"label":"More","fields":[{"kind":"text","name":"x","label":"X"}],`, 1),
		`{"title":"A","face":{"title":"A"},"blocks":[{"type":"counter","label":"N","value":1,"action":"state:n?step=1"}]}`,
		`{"title":"A","face":{"title":"A"},"blocks":[{"type":"button","label":"N","action":"state:n?step=1"}]}`,
	} {
		if _, err := widgetdef.Parse(stored(t, bad)); err == nil {
			t.Error(bad)
		}
	}
}

func TestAStateTapKeepsItsIDWhenTheWordsAroundItChange(t *testing.T) {
	ids := func(big, action string) map[string]string {
		w, err := widgetdef.Parse(stored(t, `{"title":"Cups","face":{"big":"`+big+`","buttons":[{"label":"More","action":"`+action+`"}]}}`))
		if err != nil {
			t.Fatal(err)
		}
		return widgetdef.TapIDs(w)
	}
	const at = "face.buttons.0"
	if a, b := ids("1", "state:n?step=1"), ids("2", "state:n?step=1"); a[at] == "" || a[at] != b[at] {
		t.Errorf("%v %v", a, b)
	}
	if a, b := ids("1", "state:n?step=1"), ids("1", "state:n?step=2"); a[at] == b[at] {
		t.Error("another change has the same id")
	}
	if a, b := ids("1", "cups#more"), ids("2", "cups#more"); a[at] == b[at] {
		t.Error("a function's button kept its id under other words")
	}
}

func FuzzParseState(f *testing.F) {
	for _, s := range append(goodStates, badStates...) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		tap, err := widgetdef.ParseState(in)
		if err != nil {
			return
		}
		if tap.String() != in || len(in) > widgetdef.MaxIDLength || strings.ContainsFunc(in, func(r rune) bool { return r < 0x21 || r > 0x7e }) {
			t.Fatalf("%q became %q", in, tap.String())
		}
		first := map[string]any{widgetdef.StateSet: tap.Value, widgetdef.StateToggle: false, widgetdef.StateStep: 0.0}[tap.Op]
		k, _, err := widgetdef.Kept{Initial: widgetdef.States{tap.Key: first}}.Apply(tap)
		if err != nil && !errors.Is(err, widgetdef.ErrStateLimit) {
			t.Fatalf("%q: %v", in, err)
		}
		raw, err := json.Marshal(k.Initial)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := widgetdef.ParseStates(raw); err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if n, ok := k.Values[tap.Key].(float64); ok && (n > widgetdef.MaxNumber || n < -widgetdef.MaxNumber) {
			t.Fatalf("%q made %v", in, n)
		}
	})
}

func TestOnlyTheValuesThatBrokeADrawingGo(t *testing.T) {
	k := widgetdef.Kept{Initial: widgetdef.States{"n": 0.0, "tab": "day", "open": false}, Values: widgetdef.States{"n": 4.0, "tab": "week", "open": true}}
	got := k.Without(widgetdef.States{"n": 3.0, "tab": "week"})
	if !maps.Equal(got.Values, widgetdef.States{"n": 4.0, "open": true}) || !maps.Equal(got.Initial, k.Initial) || len(k.Values) != 3 {
		t.Fatalf("%+v of %+v", got, k)
	}
	if same := k.Without(nil); !maps.Equal(same.Values, k.Values) {
		t.Fatal(same)
	}
}
