package app

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestActionsFindWhatChecksFind(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	yes, no := true, false
	dev.Update(func(s *deviceapitest.State) {
		s.Windows[0].Nodes = []deviceapi.Node{
			{Ref: "w1:0", Class: "com.example.ui.FancyButton", Role: "button", Text: "Save", Bounds: []int{0, 0, 10, 10}, Visible: &yes},
			{Ref: "w1:1", Class: "android.widget.Button", Role: "button", Text: "Save", Bounds: []int{0, 0, 10, 10}, Visible: &no},
			{Ref: "w1:2", Class: "com.example.ui.Button", Role: "button", Text: "Save as", Name: "Save a copy", Bounds: []int{0, 100, 100, 200}, Visible: &yes, Children: []deviceapi.Node{
				{Ref: "w1:2.0", Class: "android.widget.Button", Role: "button", Text: "Save", Bounds: []int{0, 100, 100, 200}, Visible: &yes},
			}},
		}
	})
	var asked deviceapi.ActRequest
	dev.Handle("ui.act", func(c *deviceapitest.Call) (any, error) {
		asked = deviceapi.ActRequest{}
		return map[string]string{"ref": "w1:0"}, json.Unmarshal(c.Params, &asked)
	})
	click := agenttools.Action{Kind: "click"}
	for name, c := range map[string]struct {
		sel agenttools.Selector
		ref string
	}{
		"a short class":            {agenttools.Selector{Class: "Button"}, "w1:2"},
		"the second of them":       {agenttools.Selector{Class: "Button", Index: 1}, "w1:2.0"},
		"with the exact text":      {agenttools.Selector{Class: "Button", Text: "Save", Exact: true}, "w1:2.0"},
		"with a name and a role":   {agenttools.Selector{Class: "Button", Name: "save a", Role: "button"}, "w1:2"},
		"none on the screen yet":   {agenttools.Selector{Class: "Button", Text: "Delete"}, ""},
		"a class with its package": {agenttools.Selector{Class: "android.widget.Button"}, ""},
	} {
		if err := ad.Act(t.Context(), 0, c.sel, click); err != nil || asked.Ref != c.ref {
			t.Errorf("%s: asked for %+v, %v", name, asked, err)
		}
		if c.ref == "" && asked.Class != "android.widget.Button" {
			t.Errorf("%s: class %q", name, asked.Class)
		}
		if c.ref != "" && (asked.Class != "" || asked.Text != "" || asked.Index != nil) {
			t.Errorf("%s: a place and conditions together: %+v", name, asked)
		}
	}
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Text: "Save", Name: "Save", Role: "button", Exact: true}, click); err != nil || !asked.Exact || asked.Role != "button" || asked.Name != "Save" {
		t.Fatalf("%+v %v", asked, err)
	}
	var swiped int
	dev.Handle("input.swipe", func(*deviceapitest.Call) (any, error) { swiped++; return nil, nil })
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Class: "Button"}, agenttools.Action{Kind: "scroll", Direction: "left"}); err != nil || swiped != 1 {
		t.Fatalf("scroll: %d swipes, %v", swiped, err)
	}
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "timeout"} })
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Class: "Switch"}, click); !errors.Is(err, agenttools.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
