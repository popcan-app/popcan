package widgets

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

func TestToHome(t *testing.T) {
	bs := func(js string) widgetdef.Blocks {
		var b widgetdef.Blocks
		if err := json.Unmarshal([]byte(js), &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	sha := strings.Repeat("ab", 32)
	cases := []struct {
		name   string
		w      Widget
		ok     bool
		blocks int
	}{
		{"hidden", Widget{ID: "w1", Title: "T", Hidden: true, Blocks: bs(`[{"type":"text","text":"x"}]`)}, false, 0},
		{"empty", Widget{ID: "w2", Title: "T"}, false, 0},
		{"stat", Widget{ID: "w3", Title: "Rain", Owner: "skill:weather", Blocks: bs(`[{"type":"stat","value":"12"},{"type":"text","text":"x"}]`)}, true, 2},
		{"bad code dropped", Widget{ID: "w4", Title: "T", Blocks: bs(`[{"type":"code","format":"ean8","value":"1","label":"x"},{"type":"divider"}]`)}, true, 1},
		{"all bad", Widget{ID: "w5", Title: "T", Blocks: bs(`[{"type":"code","format":"ean8","value":"1","label":"x"}]`)}, false, 0},
	}
	for _, c := range cases {
		hw, ok := homeOf(c.w)
		if ok != c.ok || (ok && (len(hw.Definition.Blocks) != c.blocks || hw.ID != c.w.ID || hw.By != MakerName(c.w.Owner))) {
			t.Errorf("%s: %+v %v", c.name, hw, ok)
		}
	}
	hw, _ := homeOf(Widget{ID: "w6", Title: "Card", Owner: "skill:greenleaf", Blocks: bs(`[{"type":"code","format":"qr","value":"GL-1","label":"Card"},{"type":"image","src":"asset:` + sha + `","alt":""}]`)})
	code := hw.Definition.Blocks[0].(*widgetdef.Code)
	img := hw.Definition.Blocks[1].(*widgetdef.Image)
	if hw.Skill != "greenleaf" || code.Kind != "qr" || len(code.Modules) != 21 || code.Value != "" || img.Src != "/media/"+sha {
		t.Fatalf("%+v %+v %+v", hw, code, img)
	}
	if hw, _ = homeOf(Widget{ID: "w7", Title: "T", Owner: "agent:builtin", Blocks: bs(`[{"type":"divider"}]`)}); hw.Skill != "" || hw.By != "" {
		t.Fatalf("an owner key reached the panel: %+v", hw)
	}
	if got := MakerName("skill:weather"); got != "weather" {
		t.Fatal(got)
	}
}

func TestSchemaTitleCapIsTheStoresCap(t *testing.T) {
	var s struct {
		Defs map[string]struct {
			Properties map[string]struct {
				MaxLength int `json:"maxLength"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(widgetdef.Schema(), &s); err != nil {
		t.Fatal(err)
	}
	if got := s.Defs["widget"].Properties["title"].MaxLength; got != MaxTitle {
		t.Fatalf("widgets_schema caps the title at %d, the store at %d", got, MaxTitle)
	}
}

func homeOf(w Widget) (home.HomeWidget, bool) {
	return toHome(w, View, MakerName(w.Owner))
}
