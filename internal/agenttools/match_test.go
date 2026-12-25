package agenttools

import "testing"

func TestSelectorMatch(t *testing.T) {
	t.Parallel()
	n := UINode{Class: "android.widget.Button", Role: "button", Name: "Add to cart", Text: "Add", Desc: "Add to cart", Resource: "com.example.shop:id/add"}
	for name, c := range map[string]struct {
		s    Selector
		want bool
	}{
		"part of the text":      {Selector{Text: "ad"}, true},
		"exact text":            {Selector{Text: "Add", Exact: true}, true},
		"part is not exact":     {Selector{Text: "ad", Exact: true}, false},
		"the name":              {Selector{Name: "to CART"}, true},
		"the exact name":        {Selector{Name: "to cart", Exact: true}, false},
		"the role":              {Selector{Role: "button", Text: "Add"}, true},
		"another role":          {Selector{Role: "checkbox", Text: "Add"}, false},
		"a short class":         {Selector{Class: "Button"}, true},
		"the full class":        {Selector{Class: "android.widget.Button"}, true},
		"part of a class":       {Selector{Class: "utton"}, false},
		"the end of a package":  {Selector{Class: "widget.Button"}, false},
		"a short id":            {Selector{Resource: "add"}, true},
		"the end of an id":      {Selector{Resource: "dd"}, false},
		"all but one condition": {Selector{Role: "button", Class: "Button", Text: "Remove"}, false},
	} {
		if got := c.s.Match(n); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
