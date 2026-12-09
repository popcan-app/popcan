package traffic

import (
	"slices"
	"testing"
)

func TestRingFiltersByExitAndRule(t *testing.T) {
	r := NewRing(10)
	r.Add(Flow{Device: "d1", Host: "a.example"})
	r.Add(Flow{Device: "d1", Host: "b.example", Exit: "direct", Rule: "r1"})
	r.Add(Flow{Device: "d1", Host: "c.example", Exit: "home", Rule: "r1"})
	r.Add(Flow{Device: "d1", Host: "d.example", Exit: "home"})
	r.Add(Flow{Device: "d1", Host: "e.example", Exit: "block", Rule: "r2"})
	r.Add(Flow{Device: "d2", Host: "f.example", Exit: "home", Rule: "r1"})
	hosts := func(f FlowFilter) []string {
		out := []string{}
		for _, x := range r.List(f) {
			out = append(out, x.Host)
		}
		return out
	}
	cases := []struct {
		f    FlowFilter
		want []string
	}{
		{FlowFilter{Device: "d1", Exit: "direct"}, []string{"b.example", "a.example"}},
		{FlowFilter{Device: "d1", Exit: "home"}, []string{"d.example", "c.example"}},
		{FlowFilter{Exit: "home"}, []string{"f.example", "d.example", "c.example"}},
		{FlowFilter{Device: "d1", Exit: "block"}, []string{"e.example"}},
		{FlowFilter{Device: "d1", Rule: "r1"}, []string{"c.example", "b.example"}},
		{FlowFilter{Device: "d1", Exit: "home", Rule: "r1"}, []string{"c.example"}},
		{FlowFilter{Exit: "work"}, []string{}},
		{FlowFilter{Rule: "r"}, []string{}},
		{FlowFilter{Exit: "home", Rule: "r1", After: 3, Limit: 1}, []string{"f.example"}},
	}
	for _, c := range cases {
		if got := hosts(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.f, got, c.want)
		}
	}
}
