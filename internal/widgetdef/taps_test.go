package widgetdef_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

var tapID = regexp.MustCompile(`^[a-z2-7]{16}$`)

func checkTaps(t *testing.T, w widgetdef.WidgetDefinition) {
	t.Helper()
	ids := widgetdef.TapIDs(w)
	for _, tap := range widgetdef.Taps(w) {
		_, page := widgetdef.OpenPage(tap.Action)
		if !page && tap.Action != "" && tap.Action != widgetdef.ActionAnswer && !widgetdef.ValidRef(tap.Action) && !widgetdef.ValidRun(tap.Action) {
			t.Fatalf("a tap does something unknown: %+v", tap)
		}
		if !tapID.MatchString(tap.ID) || ids[tap.At] == "" {
			t.Fatalf("%+v %v", tap, ids)
		}
	}
}

const tapped = `{"title":"Order","face":{"title":"Pizza at six","detail":"To: Home","rows":[{"title":"Margherita","action":"open:/wallet"}],"buttons":[{"label":"Cancel","action":"pizza#cancel"}]},"blocks":[
	{"type":"check","id":"todo","items":[{"id":"a","title":"Plates","detail":"Six"},{"id":"b","title":"Glasses"}]},
	{"type":"counter","label":"Slices","value":1},
	{"type":"choice","label":"Drink","action":"answer","options":[{"id":"x","label":"Water"},{"id":"y","label":"Juice"}]},
	{"type":"scroll","items":[{"id":"z","title":"Dessert","detail":"Cake","value":"4 EUR","action":"pizza#add"},{"id":"q","title":"Nothing"}]}]}`

func tapIDs(t *testing.T, js string) map[string]string {
	t.Helper()
	w, err := widgetdef.Parse(stored(t, js))
	if err != nil {
		t.Fatal(err)
	}
	checkTaps(t, w)
	return widgetdef.TapIDs(w)
}

func TestATapIDNamesWhatTheViewerSaw(t *testing.T) {
	was := tapIDs(t, tapped)
	if len(was) != 8 {
		t.Fatal(was)
	}
	for _, c := range []struct {
		from, to string
		changes  []string
	}{
		{"Pizza at six", "Pizza at nine", []string{"face.buttons.0", "face.rows.0"}},
		{"To: Home", "To: Work", []string{"face.buttons.0", "face.rows.0"}},
		{`"label":"Cancel"`, `"label":"Confirm"`, []string{"face.buttons.0"}},
		{"pizza#cancel", "pizza#again", []string{"face.buttons.0"}},
		{"Glasses", "Forks", []string{"blocks.0#b", "face.buttons.0", "face.rows.0"}},
		{"Six", "Two", []string{"blocks.0#a", "face.buttons.0", "face.rows.0"}},
		{`"title":"Plates"`, `"title":"Plates","done":true`, nil},
		{"Cake", "Pie", []string{"blocks.3#z", "face.buttons.0", "face.rows.0"}},
		{"4 EUR", "40 EUR", []string{"blocks.3#z", "face.buttons.0", "face.rows.0"}},
		{`"value":1`, `"value":5`, nil},
		{`"value":1`, `"value":1,"step":2`, []string{"blocks.1"}},
		{`"Juice"`, `"Wine"`, []string{"blocks.2#y"}},
		{"pizza#add", "pizza#drop", []string{"blocks.3#z"}},
	} {
		now := tapIDs(t, strings.Replace(tapped, c.from, c.to, 1))
		for at, id := range was {
			want := false
			for _, x := range c.changes {
				want = want || x == at
			}
			if (now[at] != id) != want {
				t.Errorf("%s to %s: %s changed %v", c.from, c.to, at, now[at] != id)
			}
		}
	}
}

func TestATapIDKnowsTheTextAboveTheButton(t *testing.T) {
	const js = `{"title":"Order","face":{"title":"Pizza","buttons":[{"label":"Cancel","action":"pizza#cancel"}]},"blocks":[{"type":"text","text":"Order 12"}]}`
	if tapIDs(t, js)["face.buttons.0"] == tapIDs(t, strings.Replace(js, "Order 12", "Order 13", 1))["face.buttons.0"] {
		t.Fatal("a press would cancel another order")
	}
}

func TestStateKeysFollowTheBlock(t *testing.T) {
	keys := func(js string) []string {
		var bs widgetdef.Blocks
		if err := json.Unmarshal([]byte(js), &bs); err != nil {
			t.Fatal(err)
		}
		return widgetdef.StateKeys(bs)
	}
	named := keys(`[{"type":"text","text":"x"},{"type":"counter","id":"a","label":"Cups","value":0},{"type":"check","id":"a","items":[]}]`)
	if named[0] != "" || named[1] != "counter:a" || named[2] != "check:a" {
		t.Fatal(named)
	}
	two := keys(`[{"type":"counter","label":"Cups","value":0},{"type":"counter","label":"Cups","value":0},{"type":"counter","label":"Jars","value":0}]`)
	if two[0] == two[1] || two[0] == two[2] || two[1] != two[0]+"~2" {
		t.Fatal(two)
	}
	if moved := keys(`[{"type":"counter","label":"Jars","value":9},{"type":"counter","label":"Cups","value":0}]`); moved[0] != two[2] || moved[1] != two[0] {
		t.Fatal("a moved block lost its value", moved, two)
	}
}

func TestTwoBlocksMayNotShareAnID(t *testing.T) {
	_, err := widgetdef.Parse(stored(t, `{"title":"T","face":{"title":"x"},"blocks":[{"type":"counter","id":"a","label":"A","value":0},{"type":"counter","id":"a","label":"B","value":0}]}`))
	if err == nil {
		t.Fatal("both would show one value")
	}
}
