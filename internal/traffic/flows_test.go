package traffic

import (
	"slices"
	"strconv"
	"testing"
)

func TestRingFiltersByExitAndRule(t *testing.T) {
	r := NewRing(10)
	r.Add(Flow{Package: "a.a", Host: "a.example"})
	r.Add(Flow{Package: "a.a", Host: "b.example", Exit: "direct", Rule: "r1"})
	r.Add(Flow{Package: "a.a", Host: "c.example", Exit: "home", Rule: "r1"})
	r.Add(Flow{Package: "a.a", Host: "d.example", Exit: "home"})
	r.Add(Flow{Package: "a.a", Host: "e.example", Exit: "block", Rule: "r2"})
	r.Add(Flow{Package: "a.b", Host: "f.example", Exit: "home", Rule: "r1"})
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
		{FlowFilter{Package: "a.a", Exit: "direct"}, []string{"b.example", "a.example"}},
		{FlowFilter{Package: "a.a", Exit: "home"}, []string{"d.example", "c.example"}},
		{FlowFilter{Exit: "home"}, []string{"f.example", "d.example", "c.example"}},
		{FlowFilter{Package: "a.a", Exit: "block"}, []string{"e.example"}},
		{FlowFilter{Package: "a.a", Rule: "r1"}, []string{"c.example", "b.example"}},
		{FlowFilter{Package: "a.a", Exit: "home", Rule: "r1"}, []string{"c.example"}},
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

func TestRingOfWork(t *testing.T) {
	r := NewRing(4)
	for i, w := range []string{"wk_a", "wk_b", "wk_a", "wk_a", "wk_a", "wk_b"} {
		r.Add(Flow{Work: w, Host: strconv.Itoa(i), RespBody: []byte("x")})
	}
	if r.Seq() != 6 {
		t.Fatalf("seq %d", r.Seq())
	}
	got := r.OfWork("wk_a", 3, 10)
	if len(got) != 2 || got[0].ID != 4 || got[1].ID != 5 || string(got[0].RespBody) != "x" {
		t.Fatalf("%+v", got)
	}
	if got := r.OfWork("wk_a", 0, 1); len(got) != 1 || got[0].ID != 5 {
		t.Fatalf("limit keeps the newest: %+v", got)
	}
	if r.OfWork("", 0, 10) != nil {
		t.Fatal("no work matched")
	}
}

func TestRingHidesForAgentsOnly(t *testing.T) {
	r := NewRing(4)
	r.Add(Flow{Work: "wk_a", RespBody: []byte("x")})
	r.Hide(func(f Flow) Flow { f.RespBody = []byte("hidden"); return f })
	if f, _ := r.Get(1); string(f.RespBody) != "x" {
		t.Fatalf("%+v", f)
	}
	if f, ok := r.View(1); !ok || string(f.RespBody) != "hidden" {
		t.Fatalf("%+v", f)
	}
	if l := r.OfWork("wk_a", 0, 10); len(l) != 1 || string(l[0].RespBody) != "hidden" {
		t.Fatalf("%+v", l)
	}
	if _, ok := r.View(9); ok {
		t.Fatal("found nothing")
	}
}

func TestTheKeyOfADeviceIsNotKept(t *testing.T) {
	r := NewRing(1)
	id := r.Add(Flow{ReqHead: map[string]string{"x-popcan-key": "pcd_a", "X-Popcan-Key": "pcd_b"}})
	f, _ := r.Get(id)
	for name, v := range f.ReqHead {
		if v != "[redacted]" {
			t.Errorf("%s: %s", name, v)
		}
	}
}
