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
			{Ref: "w1:3", Class: "com.example.ui.Button", Role: "button", Text: "Send", Bounds: []int{0, 300, 100, 400}, Visible: &yes},
		}
	})
	var asked deviceapi.ActRequest
	dev.Handle("ui.act", func(c *deviceapitest.Call) (any, error) {
		asked = deviceapi.ActRequest{}
		return map[string]string{"ref": "w1:0"}, json.Unmarshal(c.Params, &asked)
	})
	click := agenttools.Action{Kind: "click"}
	for name, c := range map[string]struct {
		sel   agenttools.Selector
		class string
		index int
	}{
		"a short class":            {agenttools.Selector{Class: "Button"}, "com.example.ui.Button", 0},
		"another full class":       {agenttools.Selector{Class: "Button", Index: 1}, "android.widget.Button", 0},
		"the same full class":      {agenttools.Selector{Class: "Button", Index: 2}, "com.example.ui.Button", 1},
		"with the exact text":      {agenttools.Selector{Class: "Button", Text: "Save", Exact: true}, "android.widget.Button", 0},
		"with a name and a role":   {agenttools.Selector{Class: "Button", Name: "save a", Role: "button"}, "com.example.ui.Button", 0},
		"none on the screen yet":   {agenttools.Selector{Class: "Button", Text: "Delete"}, "android.widget.Button", 0},
		"a class with its package": {agenttools.Selector{Class: "android.widget.Button"}, "android.widget.Button", 0},
	} {
		err := ad.Act(t.Context(), 0, c.sel, click)
		index := 0
		if asked.Index != nil {
			index = *asked.Index
		}
		if err != nil || asked.Ref != "" || asked.Class != c.class || index != c.index || asked.Text != c.sel.Text || asked.Name != c.sel.Name || asked.Role != c.sel.Role || asked.Exact != c.sel.Exact {
			t.Errorf("%s: asked for %+v, %v", name, asked, err)
		}
	}
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Text: "Save", Name: "Save", Role: "button", Exact: true}, click); err != nil || !asked.Exact || asked.Role != "button" || asked.Name != "Save" {
		t.Fatalf("%+v %v", asked, err)
	}
	var swipes []deviceapi.Swipe
	dev.Handle("input.swipe", func(c *deviceapitest.Call) (any, error) {
		var sw deviceapi.Swipe
		err := json.Unmarshal(c.Params, &sw)
		swipes = append(swipes, sw)
		return nil, err
	})
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Class: "Button", Index: 2}, agenttools.Action{Kind: "scroll", Direction: "left"}); err != nil || len(swipes) != 1 || swipes[0].Y1 != 350 {
		t.Fatalf("scroll: %+v, %v", swipes, err)
	}
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "timeout"} })
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Class: "Switch"}, click); !errors.Is(err, agenttools.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
