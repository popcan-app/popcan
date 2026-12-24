package pagedef

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

const ref = "asset:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

const full = `{"title":"Orders","icon":"package","description":"All of them","blocks":[
 {"type":"text","text":"You have **3** [orders](https://a.example)"},
 {"type":"heading","text":"Open"},
 {"type":"table","id":"all","select":true,"table":{"table":"orders","columns":["id"],"key":"id"}},
 {"type":"table","table":{"table":"lines","columns":["id"]}},
 {"type":"grid","id":"g","select":true,"items":[{"id":"p1","title":"Bread","value":"2.50","image":"` + ref + `","button":{"label":"Add","action":"shop#add","params":{"n":1}}}]},
 {"type":"widget","widget":{"title":"Sums","hideHeader":true,"blocks":[{"type":"chart","kind":"bar","label":"Sums","values":[1,2]},{"type":"button","label":"Sync","action":"shop#sync"}]}},
 {"type":"tabs","tabs":[{"label":"One","blocks":[{"type":"image","src":"` + ref + `","alt":"A shop"}]},{"label":"Two","blocks":[]}]},
 {"type":"button","label":"Cancel","action":"shop#cancel","from":"all","variant":"danger","fields":[{"kind":"text","name":"why","label":"Why"}]},
 {"type":"ask","label":"Ask the agent","from":"g","text":"Which is cheaper?"}]}`

func TestAPage(t *testing.T) {
	p, tables, err := Decode(json.RawMessage(full), "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 || string(tables["all"]) == "" || string(tables["table1"]) == "" {
		t.Fatalf("%v", tables)
	}
	if p.Blocks[1].Level != 2 || p.Blocks[2].Table != nil || len(p.Assets()) != 2 {
		t.Fatalf("%+v", p)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(again); string(b) != string(raw) {
		t.Fatalf("a stored page changed:\n%s\n%s", raw, b)
	}
	shown, taps, err := p.Show("Shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(taps) != 4 {
		t.Fatalf("%+v", taps)
	}
	if got := shown.Blocks[4].Items[0]; got.Image != "/media/"+strings.TrimPrefix(ref, "asset:") || got.Button.Tap != taps[0].ID || taps[0].Params["id"] != "p1" || taps[0].Params["n"] != 1.0 {
		t.Fatalf("%+v %+v", got, taps[0])
	}
	if shown.Blocks[5].Taps["blocks.1"] != taps[1].ID || shown.Blocks[7].Tap != taps[2].ID || taps[2].From != "all" || !taps[3].Ask || taps[3].Text != "Which is cheaper?" {
		t.Fatalf("%+v", taps)
	}
	if p.Blocks[4].Items[0].Button.Tap != "" {
		t.Fatal("showing a page changed it")
	}
}

func block(b string) string { return `{"title":"T","blocks":[` + b + `]}` }

func TestRefusals(t *testing.T) {
	grid := `{"type":"grid","id":"g","select":true,"items":[{"id":"a","title":"A"}]},`
	many := strings.TrimSuffix(strings.Repeat(`{"type":"text","text":"a"},`, MaxBlocks+1), ",")
	for name, c := range map[string][2]string{
		"no title":                {`{"blocks":[]}`, "title"},
		"an unknown member":       {`{"title":"T","html":"<b>","blocks":[]}`, "unknown field"},
		"an unknown icon":         {`{"title":"T","icon":"skull","blocks":[]}`, "icon"},
		"an unknown block":        {block(`{"type":"html","text":"<script>"}`), "type is not one of"},
		"a member of another":     {block(`{"type":"text","text":"a","src":"x"}`), `not "src"`},
		"what the server adds":    {block(`{"type":"button","label":"A","action":"shop#a","tap":"x"}`), `not "tap"`},
		"a title on a table":      {block(`{"type":"table","title":"x","table":{}}`), `not "title"`},
		"a web picture":           {block(`{"type":"image","src":"https://a.example/a.png","alt":"a"}`), "web addresses are never shown"},
		"a picture path":          {block(`{"type":"image","src":"/media/x","alt":"a"}`), "asset:"},
		"a web picture in a grid": {block(`{"type":"grid","items":[{"id":"a","title":"A","image":"https://a.example"}]}`), "web addresses"},
		"a web action":            {block(`{"type":"button","label":"A","action":"https://a.example"}`), "web address"},
		"another skill":           {block(`{"type":"button","label":"A","action":"bank#pay"}`), "its own skill"},
		"another skill in a card": {block(`{"type":"widget","widget":{"title":"W","blocks":[{"type":"button","label":"A","action":"bank#pay"}]}}`), "its own skill"},
		"another skill in a grid": {block(`{"type":"grid","items":[{"id":"a","title":"A","button":{"label":"B","action":"bank#pay"}}]}`), "its own skill"},
		"a counter":               {block(`{"type":"widget","widget":{"title":"W","face":{"big":"1"},"blocks":[{"type":"counter","label":"Cups","value":1}]}}`), "button with fields"},
		"a secret":                {block(`{"type":"widget","widget":{"title":"W","face":{"big":"1"},"blocks":[{"type":"reveal","label":"Code","button":"Show","secret":{"text":"x"}}]}}`), "button with fields"},
		"from nowhere":            {block(`{"type":"button","label":"A","action":"shop#a","from":"g"}`), "from"},
		"from what is not picked": {block(`{"type":"grid","id":"g","items":[]},{"type":"ask","label":"A","from":"g"}`), "from"},
		"ids twice":               {block(grid + `{"type":"button","label":"A","action":"shop#a","from":"g","params":{"ids":[]}}`), "ids"},
		"one id for two":          {block(grid + grid + `{"type":"text","text":"a"}`), "used once"},
		"one item twice":          {block(`{"type":"grid","items":[{"id":"a","title":"A"},{"id":"a","title":"B"}]}`), "used once"},
		"tabs in tabs":            {block(`{"type":"tabs","tabs":[{"label":"A","blocks":[{"type":"tabs","tabs":[{"label":"B","blocks":[]}]}]}]}`), "tabs do not go into tabs"},
		"a password":              {block(`{"type":"heading","text":"Your password"},{"type":"button","label":"Send","action":"shop#a","fields":[{"kind":"text","name":"a","label":"Here"}]}`), "never asks for a password"},
		"a field for a PIN":       {block(`{"type":"button","label":"Send","action":"shop#a","fields":[{"kind":"text","name":"a","label":"PIN"}]}`), "PIN"},
		"a field that is a param": {block(`{"type":"button","label":"Send","action":"shop#a","params":{"a":1},"fields":[{"kind":"text","name":"a","label":"Here"}]}`), "also in params"},
		"a bad param":             {block(`{"type":"button","label":"A","action":"shop#a","params":{"a b":1}}`), "not a name"},
		"control characters":      {block(`{"type":"text","text":"a\u0007"}`), "control characters"},
		"words turned around":     {block(`{"type":"heading","text":"a\u202eb"}`), "control characters"},
		"too many blocks":         {block(many), "at most 200 blocks"},
		"a table without a name":  {block(`{"type":"table"}`), "name of one"},
		"two values":              {block(``) + `{}`, "more than one"},
		"two captures":            {block(`{"type":"capture","mode":"qr","action":"shop#a"},{"type":"tabs","tabs":[{"label":"A","blocks":[{"type":"capture","mode":"photo","action":"shop#b"}]}]}`), "at most one capture"},
		"a capture of nothing":    {block(`{"type":"capture","mode":"video","action":"shop#a"}`), "document, qr, photo"},
		"a capture for another":   {block(`{"type":"capture","mode":"qr","action":"bank#a"}`), "its own skill"},
		"a capture without one":   {block(`{"type":"capture","mode":"qr"}`), "slug#function"},
		"a capture with a field":  {block(`{"type":"capture","mode":"qr","action":"shop#a","fields":[]}`), `not "fields"`},
		"a link to another skill": {block(`{"type":"widget","widget":{"title":"W","face":{"big":"1","buttons":[{"label":"Open","action":"open:page:bank/pay"}]}}}`), "pages of its own skill"},
	} {
		_, _, err := Decode(json.RawMessage(c[0]), "shop")
		if err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v, want %q", name, err, c[1])
		}
		if err != nil && !errors.Is(err, ErrInvalid) && !errors.Is(err, widgetdef.ErrInvalid) {
			t.Errorf("%s: %v is not a refusal", name, err)
		}
	}
	long := make([]string, 0, 10)
	for i := range 10 {
		long = append(long, fmt.Sprintf(`{"type":"text","text":%q}`, strings.Repeat(string(rune('a'+i)), MaxText/2)))
	}
	if _, _, err := Decode(json.RawMessage(block(strings.Join(long, ","))), "shop"); err == nil {
		t.Error("a page took any amount of text")
	}
}

func tapOf(t *testing.T, page string, i int) string {
	t.Helper()
	p, _, err := Decode(json.RawMessage(page), "shop")
	if err != nil {
		t.Fatal(err)
	}
	_, taps, err := p.Show("", nil)
	if err != nil {
		t.Fatal(err)
	}
	return taps[i].ID
}

func TestATapMeansWhatItsViewerSaw(t *testing.T) {
	button := `{"type":"button","label":"Pay","action":"shop#pay","params":{"order":1}}`
	head := `{"type":"heading","text":"Bread"},{"type":"text","text":"2.50"},`
	same := tapOf(t, block(head+button), 0)
	if tapOf(t, block(`{"type":"text","text":"new"},`+head+button), 0) != same {
		t.Error("something above the heading changed the button")
	}
	for name, other := range map[string]string{
		"the params": head + strings.Replace(button, "1", "2", 1),
		"the label":  head + strings.Replace(button, "Pay", "Buy", 1),
		"the action": head + strings.Replace(button, "#pay", "#buy", 1),
		"the text":   strings.Replace(head, "2.50", "250", 1) + button,
		"the head":   strings.Replace(head, "Bread", "Car", 1) + button,
	} {
		if tapOf(t, block(other), 0) == same {
			t.Errorf("%s changed and the button stayed the same", name)
		}
	}
	item := `{"type":"grid","items":[{"id":"a","title":"A","value":"1","button":{"label":"Add","action":"shop#add"}}]}`
	if tapOf(t, block(item), 0) == tapOf(t, block(strings.Replace(item, `"value":"1"`, `"value":"9"`, 1)), 0) {
		t.Error("the price of an item changed and its button stayed the same")
	}
}

func TestAPageNeverAsksForASecretAnywhere(t *testing.T) {
	const field = `{"type":"button","label":"Send","action":"shop#a","fields":[{"kind":"text","name":"a","label":"Here"}]}`
	const card = `{"type":"widget","widget":{"title":"W","blocks":[{"type":"button","label":"Send","action":"shop#a","fields":[{"kind":"text","name":"a","label":"Here"}]}]}}`
	const says = `{"type":"text","text":"Type your bank password"}`
	for name, page := range map[string]string{
		"below the button":      block(field + `,` + says),
		"above another heading": block(says + `,{"type":"heading","text":"Go on"},` + field),
		"in the description":    `{"title":"T","description":"Type your bank password","blocks":[` + field + `]}`,
		"in a caption":          block(`{"type":"image","src":"` + ref + `","alt":"a","caption":"Type your password"},` + field),
		"above a card":          block(says + `,` + card),
		"in a card beside it":   block(`{"type":"widget","widget":{"title":"Your password","blocks":[{"type":"stat","value":"1"}]}},` + field),
		"around the tabs":       block(says + `,{"type":"tabs","tabs":[{"label":"A","blocks":[` + field + `]}]}`),
		"in the tabs above it":  block(`{"type":"tabs","tabs":[{"label":"A","blocks":[` + says + `]}]},` + field),
		"between its letters":   block(`{"type":"text","text":"Your P**I**N"},` + field),
		"as an empty grid":      block(`{"type":"grid","items":[],"empty":"Type your password"},` + field),
	} {
		if _, _, err := Decode(json.RawMessage(page), "shop"); err == nil || !strings.Contains(err.Error(), "password") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, page := range map[string]string{
		"no field":       block(says + `,{"type":"button","label":"Open","action":"shop#a"}`),
		"another tab":    block(`{"type":"tabs","tabs":[{"label":"A","blocks":[` + says + `]},{"label":"B","blocks":[` + field + `]}]}`),
		"goods for sale": block(`{"type":"grid","items":[{"id":"a","title":"Pin badge"}]},` + field),
	} {
		if _, _, err := Decode(json.RawMessage(page), "shop"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAButtonInAGridStandsUnderItsWords(t *testing.T) {
	grid := `{"type":"grid","items":[{"id":"a","title":"A","button":{"label":"Yes","action":"shop#add"}}]}`
	if tapOf(t, block(`{"type":"heading","text":"Order again?"},`+grid), 0) == tapOf(t, block(`{"type":"heading","text":"Keep it?"},`+grid), 0) {
		t.Error("the question above a grid changed and its buttons stayed the same")
	}
	if tapOf(t, block(`{"type":"text","text":"Goes to Vienna"},`+grid), 0) == tapOf(t, block(`{"type":"text","text":"Goes to Berlin"},`+grid), 0) {
		t.Error("the words above a grid changed and its buttons stayed the same")
	}
}

func TestWhatIsPressedUnderAPageIsNotLostInACard(t *testing.T) {
	card := `{"type":"widget","widget":{"title":"W","blocks":[{"type":"button","label":"Yes","action":"shop#add"}]}}`
	if tapOf(t, block(`{"type":"heading","text":"Order again?"},`+card), 0) == tapOf(t, block(`{"type":"heading","text":"Keep it?"},`+card), 0) {
		t.Error("the question above a card changed and its button stayed the same")
	}
}

func TestStatefulBlocksInARow(t *testing.T) {
	for _, b := range []string{`{"type":"prompt","label":"Answer","button":"Send","to":"Them","action":"shop#send"}`, `{"type":"counter","label":"Cups","value":1}`, `{"type":"reveal","label":"Code","button":"Show","secret":{"text":"x"}}`} {
		if _, _, err := Decode(json.RawMessage(block(`{"type":"widget","widget":{"title":"W","blocks":[{"type":"row","blocks":[`+b+`]}]}}`)), "shop"); err == nil {
			t.Errorf("%s came in through a row", b)
		}
	}
}

func TestACapture(t *testing.T) {
	page := block(`{"type":"heading","text":"Scan"},{"type":"capture","mode":"document","action":"shop#save","label":"Receipt"},{"type":"widget","widget":{"title":"W","face":{"big":"1","buttons":[{"label":"QR","action":"open:page:shop/scan?mode=qr"}]}}}`)
	p, _, err := Decode(json.RawMessage(page), "shop")
	if err != nil {
		t.Fatal(err)
	}
	shown, taps, err := p.Show("Shop", nil)
	if err != nil || len(taps) != 2 {
		t.Fatal(err, taps)
	}
	if c := taps[0]; c.Capture != "document" || c.Action != "shop#save" || shown.Blocks[1].Tap != c.ID {
		t.Fatalf("%+v", c)
	}
	if o := taps[1]; o.Open != "/pages/shop/scan?mode=qr" || o.Action != "" {
		t.Fatalf("%+v", o)
	}
	button := tapOf(t, block(`{"type":"heading","text":"Scan"},{"type":"button","label":"Receipt","action":"shop#save"}`), 0)
	if button == taps[0].ID {
		t.Fatal("a capture and a button of the same words share a tap")
	}
	raw, _ := json.Marshal(p)
	if again, err := Parse(string(raw)); err != nil || again.Blocks[1].Mode != "document" {
		t.Fatal(err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(full)
	f.Add(block(`{"type":"capture","mode":"qr","action":"shop#a","label":"Scan"}`))
	f.Add(block(`{"type":"tabs","tabs":[{"label":"a","blocks":[{"type":"ask","label":"b"}]}]}`))
	f.Add(`{"title":"a","blocks":null}`)
	f.Add(`{"title":"a","state":{"n":1,"open":true},"blocks":[{"type":"button","label":"b","action":"state:n?step=-1&min=0"},{"type":"button","label":"c","action":"state:open=false"}]}`)
	f.Fuzz(func(t *testing.T, raw string) {
		p, tables, err := Decode(json.RawMessage(raw), "shop")
		if err != nil {
			return
		}
		n := 0
		p.Walk(func(b *PageBlock) {
			n++
			if b.Type == TypeTable && len(tables[b.ID]) == 0 {
				t.Fatal("a table without its query")
			}
		})
		if n > MaxBlocks || len(tables) > MaxTables {
			t.Fatal("caps")
		}
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(string(b)); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		shown, taps, err := p.Show("x", nil)
		if err != nil {
			t.Fatalf("a checked page cannot be shown: %v", err)
		}
		for _, tap := range taps {
			if widgetdef.IsState(tap.Action) {
				if err := p.States.CheckStates([]string{tap.Action}); err != nil {
					t.Fatalf("a tap on a value the page does not keep: %v", err)
				}
				continue
			}
			if tap.Action != "" && !strings.HasPrefix(tap.Action, "shop#") {
				t.Fatalf("a button of another: %+v", tap)
			}
		}
		shown.Walk(func(b *PageBlock) {
			if b.Src != "" && !strings.HasPrefix(b.Src, widgetdef.MediaPrefix) {
				t.Fatalf("a picture from %q", b.Src)
			}
			for _, it := range b.Items {
				if it.Image != "" && !strings.HasPrefix(it.Image, widgetdef.MediaPrefix) {
					t.Fatalf("a picture from %q", it.Image)
				}
			}
		})
	})
}

func TestAButtonChangesAKeptValue(t *testing.T) {
	keeps := func(state, blocks string) string {
		return `{"title":"T","state":` + state + `,"blocks":[` + blocks + `]}`
	}
	const state = `{"tab":"day","n":1,"open":false}`
	const button = `{"type":"button","label":"Week","action":"state:tab=\"week\""}`
	const item = `{"type":"grid","items":[{"id":"a","title":"A","value":"1","button":{"label":"More","action":"state:n?step=1&max=9"}}]}`
	const card = `{"type":"widget","widget":{"title":"W","face":{"big":"1","buttons":[{"label":"Turn","action":"state:open?toggle"}]}}}`
	p, _, err := Decode(json.RawMessage(keeps(state, button+","+item+","+card)), "shop")
	if err != nil || len(p.States) != 3 {
		t.Fatal(p.States, err)
	}
	raw, err := json.Marshal(p)
	if err != nil || strings.Contains(string(raw), `"state"`) {
		t.Fatal("a stored page carries its values", err, string(raw))
	}
	stored, err := Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, taps, err := stored.Show("", nil)
	if err != nil || len(taps) != 3 {
		t.Fatal(taps, err)
	}
	for i, want := range []string{`state:tab="week"`, "state:n?step=1&max=9", "state:open?toggle"} {
		if taps[i].Action != want {
			t.Error(taps[i])
		}
	}
	other := `{"type":"heading","text":"New"},` + button + "," + strings.Replace(item, `"value":"1"`, `"value":"2"`, 1) + "," + strings.Replace(card, `"big":"1"`, `"big":"2"`, 1)
	for i, tap := range taps {
		if got := tapOf(t, keeps(state, other), i); got != tap.ID {
			t.Errorf("%s: words around a press changed it", tap.Action)
		}
	}
	for name, page := range map[string]string{
		"no such value":      keeps(`{}`, button),
		"no state":           block(button),
		"another type":       keeps(`{"tab":1}`, button),
		"with fields":        keeps(state, strings.Replace(button, `"label"`, `"fields":[{"kind":"text","name":"a","label":"A"}],"label"`, 1)),
		"with params":        keeps(state, strings.Replace(button, `"label"`, `"params":{"a":1},"label"`, 1)),
		"with rows":          keeps(state, item+`,`+strings.Replace(button, `"label"`, `"from":"g","label"`, 1)),
		"a capture":          keeps(state, `{"type":"capture","mode":"qr","action":"state:open?toggle","label":"A"}`),
		"a counter":          keeps(state, `{"type":"widget","widget":{"title":"W","blocks":[{"type":"counter","label":"A","value":1,"action":"state:n?step=1"}]}}`),
		"a value of no kind": keeps(`{"tab":[1]}`, button),
		"too long a text":    keeps(`{"tab":"`+strings.Repeat("a", 65)+`"}`, button),
		"code":               keeps(state, strings.Replace(button, `=\"week\"`, `=() => 1`, 1)),
	} {
		if _, _, err := Decode(json.RawMessage(page), "shop"); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := Parse(keeps(state, button)); err == nil {
		t.Error("a stored page brought values")
	}
}
