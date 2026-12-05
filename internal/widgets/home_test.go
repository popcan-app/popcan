package widgets

import "testing"

func TestToHome(t *testing.T) {
	cases := []struct {
		name string
		w    Widget
		ok   bool
		kind string
	}{
		{"hidden", Widget{ID: "w1", Hidden: true, Blocks: []Block{{Kind: "stat"}}}, false, ""},
		{"empty", Widget{ID: "w2"}, false, ""},
		{"stat", Widget{ID: "w3", Title: "Rain", Owner: "skill:weather", Blocks: []Block{{Kind: "stat", Value: "12"}, {Kind: "text", Text: "x"}}}, true, "stat"},
		{"list", Widget{ID: "w4", Blocks: []Block{{Kind: "list", Items: []Item{{ID: "a", Title: "A", Status: "ok"}}}}}, true, "list"},
		{"progress", Widget{ID: "w5", Blocks: []Block{{Kind: "progress", Current: 3, Max: 4, Label: "Steps"}}}, true, "progress"},
	}
	for _, c := range cases {
		hw, ok := ToHome(c.w)
		if ok != c.ok || (ok && (hw.Body.Kind != c.kind || hw.ID != c.w.ID || hw.By != c.w.Owner)) {
			t.Errorf("%s: %+v %v", c.name, hw, ok)
		}
	}
	hw, _ := ToHome(Widget{ID: "w5", Blocks: []Block{{Kind: "progress", Label: "Steps"}}})
	if hw.Body.Caption != "Steps" {
		t.Fatal(hw.Body)
	}
	hw, _ = ToHome(Widget{ID: "w6", Owner: "skill:greenleaf", Blocks: []Block{{
		Kind: "shortcuts", Shortcuts: []Shortcut{{ID: "p", Label: "P", Icon: "play", Run: "greenleaf#p"}},
		Shots: []Shot{{ID: "g", Label: "G", Failed: true}}, Action: "Go", Run: "greenleaf#go",
	}}})
	if hw.Skill != "greenleaf" || len(hw.Body.Shortcuts) != 1 || hw.Body.Shortcuts[0].Run != "greenleaf#p" || len(hw.Body.Shots) != 1 || !hw.Body.Shots[0].Failed || hw.Body.Run != "greenleaf#go" || hw.Body.Action != "Go" {
		t.Fatalf("actions %+v", hw)
	}
	if hw, _ = ToHome(Widget{ID: "w7", Owner: "agent", Blocks: []Block{{Kind: "text"}}}); hw.Skill != "" {
		t.Fatal(hw.Skill)
	}
	hw, _ = ToHome(Widget{ID: "w4", Blocks: []Block{{Kind: "list", Items: []Item{{ID: "a", Title: "A"}}}}})
	if len(hw.Body.Items) != 1 || hw.Body.Items[0].Title != "A" {
		t.Fatal(hw.Body.Items)
	}
}
